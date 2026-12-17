package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

//go:embed web/*
var webFiles embed.FS

type server struct{}

type modelOverrideCtxKey string

const modelOverrideKey modelOverrideCtxKey = "model"

func main() {
	_ = godotenv.Load(".env")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", staticHandler)
	mux.HandleFunc("GET /api/health", healthHandler)
	mux.HandleFunc("POST /api/detect", detectHandler)
	mux.HandleFunc("GET /api/models", modelsHandler)
	mux.HandleFunc("POST /api/discord", discordHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	address := ":" + strings.TrimPrefix(port, ":")
	log.Printf("cam-detector berjalan di http://localhost%s", address)
	if err := http.ListenAndServe(address, logging(mux)); err != nil {
		log.Fatal(err)
	}
}

func staticHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	// prevent traversal
	clean := path
	if strings.Contains(clean, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := webFiles.ReadFile("web/" + clean)
	if err != nil {
		// SPA fallback to index.html
		data, err = webFiles.ReadFile("web/index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		clean = "index.html"
	}
	if clean == "index.html" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		base := scheme + "://" + r.Host
		html := strings.ReplaceAll(string(data), "{{BASE_URL}}", base)
		w.Header().Set("content-type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
		return
	}
	// content type by extension
	ct := "application/octet-stream"
	switch {
	case strings.HasSuffix(clean, ".png"):
		ct = "image/png"
	case strings.HasSuffix(clean, ".jpg"), strings.HasSuffix(clean, ".jpeg"):
		ct = "image/jpeg"
	case strings.HasSuffix(clean, ".js"):
		ct = "application/javascript; charset=utf-8"
	case strings.HasSuffix(clean, ".json"):
		ct = "application/json; charset=utf-8"
	case strings.HasSuffix(clean, ".css"):
		ct = "text/css; charset=utf-8"
	case strings.HasSuffix(clean, ".html"):
		ct = "text/html; charset=utf-8"
	}
	w.Header().Set("content-type", ct)
	if strings.HasPrefix(clean, "og-image") {
		w.Header().Set("cache-control", "public, max-age=86400")
	}
	_, _ = w.Write(data)
}

// discordHandler mengirim pesan ke Discord webhook (DISCORD_WEBHOOK_URL).
func discordHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&payload)
	msg := strings.TrimSpace(payload.Message)
	if msg == "" {
		msg = "Deteksi dimulai"
	}
	webhook := strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_URL"))
	if webhook == "" {
		writeJSON(w, http.StatusOK, map[string]any{"sent": false, "reason": "DISCORD_WEBHOOK_URL belum diatur"})
		return
	}
	body, _ := json.Marshal(map[string]string{"content": msg})
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeErrorStatus(w, http.StatusBadGateway, fmt.Errorf("discord HTTP %d", resp.StatusCode))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// modelsHandler mengembalikan daftar model gratis dari OpenRouter.
func modelsHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://openrouter.ai/api/v1/models", nil)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeErrorStatus(w, http.StatusBadGateway, fmt.Errorf("openrouter models HTTP %d", resp.StatusCode))
		return
	}
	var orResp struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Pricing struct {
				Prompt string `json:"prompt"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &orResp); err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	type modelInfo struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Free bool   `json:"free"`
	}
	models := make([]modelInfo, 0)
	for _, m := range orResp.Data {
		free := m.Pricing.Prompt == "0" || strings.HasSuffix(m.ID, ":free") || strings.Contains(strings.ToLower(m.Name), "free")
		if !free {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(m.ID), q) && !strings.Contains(strings.ToLower(m.Name), q) {
			continue
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		models = append(models, modelInfo{ID: m.ID, Name: name, Free: true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func detectHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeErrorStatus(w, http.StatusRequestEntityTooLarge, errors.New("payload terlalu besar (maks 5 MB)"))
		return
	}
	if len(data) == 0 {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("body gambar kosong"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if m := strings.TrimSpace(r.Header.Get("X-Model")); m != "" {
		ctx = context.WithValue(ctx, modelOverrideKey, m)
	} else if m := strings.TrimSpace(r.URL.Query().Get("model")); m != "" {
		ctx = context.WithValue(ctx, modelOverrideKey, m)
	}

	result, err := DetectFrame(ctx, data)
	if err != nil {
		writeErrorStatus(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeErrorStatus(w http.ResponseWriter, status int, err error) {
	log.Printf("request error: %v", err)
	writeJSON(w, status, map[string]any{"error": err.Error()})
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(started).Round(time.Millisecond))
	})
}
