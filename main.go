package main

import (
	"context"
	"embed"
	"encoding/json"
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

func main() {
	_ = godotenv.Load(".env")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", staticHandler)
	mux.HandleFunc("GET /api/health", healthHandler)
	mux.HandleFunc("POST /api/detect", detectHandler)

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
