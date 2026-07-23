package main
import (
	"fmt"
	"log"
	"github.com/gorilla/websocket"
)
func main() {
	url := "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=AIzaSyDPi7IA_1em3fHvBI5FnFwojgzDgW_2mwg"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil { log.Fatal(err) }
	defer conn.Close()
	
	setupMsg := `{"setup": {"model": "models/gemini-2.5-flash-native-audio-preview-12-2025", "generationConfig": {"responseModalities": ["AUDIO"]}}}`
	err = conn.WriteMessage(websocket.TextMessage, []byte(setupMsg))
	if err != nil { log.Fatal(err) }

	_, msg, err := conn.ReadMessage()
	if err != nil { log.Fatal(err) }
	fmt.Printf("Setup Resp: %s\n", string(msg))

	clientMsg := `{"clientContent": {"turns": [{"role": "user", "parts": [{"text": "Hello!"}]}], "turnComplete": true}}`
	conn.WriteMessage(websocket.TextMessage, []byte(clientMsg))
	
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Model Resp: %s\n", string(msg))
	}
}
