// Run after changing the example module path if desired:
//
//	go run ./example
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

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
			if requestError, ok := errors.AsType[*httpx.RequestError](err); ok {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("listening on %s", cfg.Addr)
	if err := httpx.Serve(ctx, cfg.Addr, handler); err != nil {
		log.Fatal(err)
	}
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	if err := httpx.WriteProblem(w, httpx.Problem{Status: status, Detail: detail}); err != nil {
		log.Printf("write problem: %v", err)
	}
}
