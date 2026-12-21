// Run after changing the example module path if desired:
//
//	go run ./example
package main

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/esrid/utils-go/config"
	"github.com/esrid/utils-go/headers"
	"github.com/esrid/utils-go/httpx"
	"github.com/esrid/utils-go/pagination"
)

type Config struct {
	Addr string `env:"ADDR" default:":8080"`
}

type Message struct {
	Text string `json:"text"`
}

// Validate is called by httpx.ReadJSON.
func (m Message) Validate() error {
	if m.Text == "" {
		return &httpx.RequestError{Status: http.StatusUnprocessableEntity, Message: "text is required"}
	}
	return nil
}

func main() {
	cfg, err := config.Load[Config]()
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}); err != nil {
			log.Printf("response error: %v", err)
		}
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		page, err := pagination.Parse(r.URL.Query(), 20, 100, 10_000)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid pagination parameters")
			return
		}
		if err := httpx.WriteJSON(w, http.StatusOK, page); err != nil {
			log.Printf("response error: %v", err)
		}
	})
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		payload, err := httpx.ReadJSON[Message](w, r, 64<<10)
		if err != nil {
			var requestError *httpx.RequestError
			if errors.As(err, &requestError) {
				writeProblem(w, requestError.Status, requestError.Message)
			} else {
				writeProblem(w, http.StatusInternalServerError, "internal error")
			}
			return
		}
		if err := httpx.WriteJSON(w, http.StatusOK, payload); err != nil {
			log.Printf("response error: %v", err)
		}
	})

	handler := headers.Browser(headers.Options{})(mux)
	// Built into Go since 1.25. Useful when browser cookies authenticate
	// state-changing routes. Review its assumptions for your deployment.
	handler = http.NewCrossOriginProtection().Handler(handler)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second, // includes the body: stops slow uploads
		WriteTimeout:      30 * time.Second, // raise or remove for streaming
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("listening on %s", cfg.Addr)
	log.Fatal(server.ListenAndServe())
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	if err := httpx.WriteProblem(w, httpx.Problem{Status: status, Detail: detail}); err != nil {
		log.Printf("write problem: %v", err)
	}
}
