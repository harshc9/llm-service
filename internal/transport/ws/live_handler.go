package ws

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/harshc9/llm-service/internal/domain/quota"
	"github.com/harshc9/llm-service/internal/domain/routing"
	"github.com/harshc9/llm-service/internal/domain/usage"
	"github.com/harshc9/llm-service/internal/infra/crypto"
	"github.com/labstack/echo/v4"
)

type LiveHandler struct {
	routingEngine *routing.Engine
	usageService  *usage.Service
	quotaMgr      *quota.Manager
	upgrader      websocket.Upgrader
	masterKey     []byte
}

func NewLiveHandler(
	routingEngine *routing.Engine,
	usageService *usage.Service,
	quotaMgr *quota.Manager,
	masterKey string,
) *LiveHandler {
	return &LiveHandler{
		routingEngine: routingEngine,
		usageService:  usageService,
		quotaMgr:      quotaMgr,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true }, // Relax for MVP
		},
		masterKey: []byte(masterKey),
	}
}

// Proxy godoc
// @Summary Gemini Live WebSocket Proxy
// @Description Establish a bidirectional multimodal session with Gemini Live
// @Tags generation
// @Security BearerAuth
// @Router /v1/live [get]
func (h *LiveHandler) Proxy(c echo.Context) error {
	clientID := c.Get("client_id").(uuid.UUID)
	requestID := uuid.New()
	startTime := time.Now()

	modality := c.QueryParam("modality")
	if modality == "" {
		modality = "text" // Default to text
	}
	modalityConfig := `"TEXT"`
	if modality == "audio" {
		modalityConfig = `"AUDIO"`
	}

	var candidate *routing.Candidate
	var geminiConn *websocket.Conn
	var lastErr error
	var finalStatusCode int = http.StatusOK // Assume OK if dialed successfully

	for retry := 0; retry < 3; retry++ {
		cand, err := h.routingEngine.SelectRoute(c.Request().Context(), "live")
		if err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "no healthy live routes: " + err.Error()})
		}

		apiKey, err := crypto.Decrypt(cand.Key.SecretCiphertext, h.masterKey)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "config error"})
		}

		geminiURL := fmt.Sprintf("wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=%s", apiKey)

		conn, resp, err := websocket.DefaultDialer.DialContext(c.Request().Context(), geminiURL, nil)
		if err != nil {
			statusCode := 0
			if resp != nil {
				statusCode = resp.StatusCode
			}
			
			if statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable || statusCode == http.StatusInternalServerError {
				h.quotaMgr.MarkDegraded(c.Request().Context(), cand.Project.ID, 5*time.Minute)
				lastErr = fmt.Errorf("dial failed with status %d: %v", statusCode, err)
				continue // Try next route
			}
			
			return c.JSON(http.StatusBadGateway, map[string]string{"error": "failed to connect to gemini: " + err.Error()})
		}

		// Inject the Setup message using the selected model and requested modality
		setupMsg := fmt.Sprintf(`{"setup": {"model": "%s", "generationConfig": {"responseModalities": [%s]}}}`, cand.Model.ModelName, modalityConfig)
		if err := conn.WriteMessage(websocket.TextMessage, []byte(setupMsg)); err != nil {
			conn.Close()
			lastErr = fmt.Errorf("failed to send setup message: %v", err)
			continue
		}

		candidate = cand
		geminiConn = conn
		break
	}

	if geminiConn == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "failed after retries: " + lastErr.Error()})
	}
	defer geminiConn.Close()

	// 2. Upgrade client connection (only after we secure a Gemini connection)
	clientConn, err := h.upgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		// Log and record usage event even if client disconnects early
		log.Printf("client upgrade failed: %v", err)
		finalStatusCode = http.StatusBadRequest
		h.recordUsage(c.Request().Context(), clientID, requestID, candidate, startTime, finalStatusCode)
		return err
	}
	defer clientConn.Close()

	// Track connection as 1 request (cannot easily parse tokens from raw binary frames)
	h.quotaMgr.IncrementUsage(c.Request().Context(), candidate.Project.ID, 1)

	// 4. Proxy messages
	errChan := make(chan error, 2)

	// Client -> Gemini
	go func() {
		for {
			messageType, payload, err := clientConn.ReadMessage()
			if err != nil {
				errChan <- err
				return
			}
			if err := geminiConn.WriteMessage(messageType, payload); err != nil {
				errChan <- err
				return
			}
		}
	}()

	// Gemini -> Client
	go func() {
		for {
			messageType, payload, err := geminiConn.ReadMessage()
			if err != nil {
				errChan <- err
				return
			}
			if err := clientConn.WriteMessage(messageType, payload); err != nil {
				errChan <- err
				return
			}
		}
	}()

	// Wait for any side to close or error
	select {
	case <-c.Request().Context().Done():
		// normal closure
	case err := <-errChan:
		log.Printf("ws proxy ended with error: %v", err)
		if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
			finalStatusCode = http.StatusInternalServerError
			// Mark degraded if we get a sudden internal error (like 1011) from Google
			h.quotaMgr.MarkDegraded(context.Background(), candidate.Project.ID, 5*time.Minute)
		}
	}

	h.recordUsage(context.Background(), clientID, requestID, candidate, startTime, finalStatusCode)
	return nil
}

func (h *LiveHandler) recordUsage(ctx context.Context, clientID, requestID uuid.UUID, candidate *routing.Candidate, startTime time.Time, statusCode int) {
	if candidate == nil {
		return
	}
	latency := int(time.Since(startTime).Milliseconds())
	usageEvent := &usage.UsageEvent{
		ID:           uuid.New(),
		RequestID:    requestID,
		ClientID:     clientID,
		ProjectID:    candidate.Project.ID,
		ApiKeyID:     candidate.Key.ID,
		ModelName:    candidate.Model.ModelName,
		Feature:      "live",
		Endpoint:     "/v1/live",
		StatusCode:   statusCode,
		InputTokens:  0, // Handled implicitly by duration/binary frames in real environments
		OutputTokens: 0,
		LatencyMs:    latency,
		CreatedAt:    time.Now(),
	}
	_ = h.usageService.RecordEvent(ctx, usageEvent)
}
