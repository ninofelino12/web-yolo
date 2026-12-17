package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/felinonino500-maker/felino-mod/chatbot"
)

// DetectionResult adalah hasil deteksi yang dikembalikan oleh endpoint /api/detect.
type DetectionResult struct {
	Category string  `json:"category"` // person | animal | none
	Label    string  `json:"label"`    // maling | <nama_binatang> | ""
	RawLabel string  `json:"raw_label"`
	Score    float64 `json:"score"`
}

// personLabels berisi label mentah yang dianggap sebagai orang.
var personLabels = map[string]bool{
	"person": true,
	"human":  true,
	"man":    true,
	"woman":  true,
	"child":  true,
	"orang":  true,
	"people": true,
	"maling": true,
}

// IsPersonLabel melaporkan apakah label mentah termasuk kategori orang.
func IsPersonLabel(raw string) bool {
	return personLabels[strings.ToLower(strings.TrimSpace(raw))]
}

// MapLabelToAlert mengubah label mentah menjadi label peringatan yang ditampilkan.
// Label orang menjadi "maling"; nama binatang dipertahankan.
func MapLabelToAlert(rawLabel string) string {
	trimmed := strings.TrimSpace(rawLabel)
	if trimmed == "" {
		return ""
	}
	if IsPersonLabel(trimmed) {
		return "maling"
	}
	return trimmed
}

// ClassifyLabel menentukan kategori dan label peringatan dari label mentah.
func ClassifyLabel(rawLabel string) (string, string) {
	trimmed := strings.TrimSpace(rawLabel)
	if trimmed == "" {
		return "none", ""
	}
	if IsPersonLabel(trimmed) {
		return "person", "maling"
	}
	return "animal", trimmed
}

// DetectFrame bertindak sebagai adapter deteksi. Implementasi saat ini
// memakai Gemini vision bila GEMINI_API_KEY tersedia, dengan fallback
// placeholder bila tidak tersedia atau terjadi error.
func DetectFrame(ctx context.Context, image []byte) (DetectionResult, error) {
	mime := detectImageMIME(image)
	if mime == "" {
		return DetectionResult{Category: "none"}, fmt.Errorf("format gambar tidak didukung")
	}

	// OpenRouter (free provider) bila OPENROUTER_API_KEY tersedia.
	orKey := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY"))
	if orKey != "" {
		return detectWithOpenRouter(ctx, orKey, mime, image)
	}

	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if apiKey == "" {
		// Coba felino-mod chatbot sebagai adapter placeholder.
		if client, err := chatbot.NewFromEnv(); err == nil && client != nil {
			// Modul chatbot tidak mendukung gambar; kembalikan none.
			_ = client
		}
		return DetectionResult{Category: "none", RawLabel: "", Score: 0}, nil
	}

	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = os.Getenv("AI_MODEL")
	}
	if strings.TrimSpace(model) == "" {
		model = "gemini-3-flash-preview"
	}

	prompt := `Analisis gambar ini. Tentukan apakah objek utama adalah orang (person) atau binatang (animal), atau tidak ada objek (none).
Kembalikan HANYA JSON valid dengan format:
{"category":"person|animal|none","label":"<jika person: person; jika animal: nama binatang dalam bahasa Inggris; jika none: kosong>","score":<angka 0-1>}`

	b64 := base64.StdEncoding.EncodeToString(image)
	body := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]any{
					{"text": prompt},
					{"inlineData": map[string]string{
						"mimeType": mime,
						"data":     b64,
					}},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.1,
			"responseMimeType": "application/json",
		},
	}

	payload, _ := json.Marshal(body)
	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return DetectionResult{Category: "none"}, err
	}
	q := req.URL.Query()
	q.Set("key", apiKey)
	req.URL.RawQuery = q.Encode()
	req.Header.Set("content-type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return DetectionResult{Category: "none"}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectionResult{Category: "none"}, fmt.Errorf("gemini HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var geminiResp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &geminiResp); err != nil {
		return DetectionResult{Category: "none"}, err
	}
	if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
		return DetectionResult{Category: "none"}, fmt.Errorf("gemini: tidak ada candidate")
	}
	text := strings.TrimSpace(geminiResp.Candidates[0].Content.Parts[0].Text)

	var parsed struct {
		Category string  `json:"category"`
		Label    string  `json:"label"`
		Score    float64 `json:"score"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		// Coba ekstrak JSON dari teks.
		start := strings.Index(text, "{")
		end := strings.LastIndex(text, "}")
		if start >= 0 && end > start {
			_ = json.Unmarshal([]byte(text[start:end+1]), &parsed)
		}
	}

	category := strings.ToLower(strings.TrimSpace(parsed.Category))
	if category != "person" && category != "animal" && category != "none" {
		category = "none"
	}
	rawLabel := strings.TrimSpace(parsed.Label)
	if rawLabel == "" {
		if category == "person" {
			rawLabel = "person"
		} else if category == "none" {
			rawLabel = ""
		}
	}

	alert := MapLabelToAlert(rawLabel)
	if category == "person" {
		alert = "maling"
	}
	if category == "none" {
		alert = ""
		rawLabel = ""
	}

	score := parsed.Score
	if score <= 0 {
		score = 0.9
	}

	return DetectionResult{
		Category: category,
		Label:    alert,
		RawLabel: rawLabel,
		Score:    score,
	}, nil
}

// detectWithOpenRouter memakai OpenRouter chat completions (model gratis).
func detectWithOpenRouter(ctx context.Context, apiKey, mime string, image []byte) (DetectionResult, error) {
	model := strings.TrimSpace(os.Getenv("OPENROUTER_MODEL"))
	if model == "" {
		model = "openrouter/free"
	}
	if v, ok := ctx.Value(modelOverrideKey).(string); ok && strings.TrimSpace(v) != "" {
		model = strings.TrimSpace(v)
	}

	prompt := `Analyze this image. Determine whether the main object is a person, an animal, or none.
Return ONLY valid JSON with this format:
{"category":"person|animal|none","label":"if person: person; if animal: animal name in English; if none: empty","score":<number 0-1>}`

	b64 := base64.StdEncoding.EncodeToString(image)
	body := map[string]any{
		"model": model,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": prompt},
					{"type": "image_url", "image_url": map[string]string{
						"url": "data:" + mime + ";base64," + b64,
					}},
				},
			},
		},
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return DetectionResult{Category: "none"}, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("authorization", "Bearer "+apiKey)
	req.Header.Set("HTTP-Referer", "https://web-yolo.vercel.app")
	req.Header.Set("X-Title", "cam-detector")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return DetectionResult{Category: "none"}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectionResult{Category: "none"}, fmt.Errorf("openrouter HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var orResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &orResp); err != nil {
		return DetectionResult{Category: "none"}, err
	}
	if len(orResp.Choices) == 0 {
		return DetectionResult{Category: "none"}, fmt.Errorf("openrouter: tidak ada choice")
	}
	text := strings.TrimSpace(orResp.Choices[0].Message.Content)

	var parsed struct {
		Category string  `json:"category"`
		Label    string  `json:"label"`
		Score    float64 `json:"score"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		start := strings.Index(text, "{")
		end := strings.LastIndex(text, "}")
		if start >= 0 && end > start {
			_ = json.Unmarshal([]byte(text[start:end+1]), &parsed)
		}
	}

	category := strings.ToLower(strings.TrimSpace(parsed.Category))
	if category != "person" && category != "animal" && category != "none" {
		category = "none"
	}
	rawLabel := strings.TrimSpace(parsed.Label)
	if rawLabel == "" {
		if category == "person" {
			rawLabel = "person"
		}
	}

	alert := MapLabelToAlert(rawLabel)
	if category == "person" {
		alert = "maling"
	}
	if category == "none" {
		alert = ""
		rawLabel = ""
	}

	score := parsed.Score
	if score <= 0 {
		score = 0.9
	}

	return DetectionResult{
		Category: category,
		Label:    alert,
		RawLabel: rawLabel,
		Score:    score,
	}, nil
}

// DetectFrameBytes adalah pembungkus tanpa context.
func DetectFrameBytes(image []byte) (DetectionResult, error) {
	return DetectFrame(context.Background(), image)
}

// Detect adalah alias untuk DetectFrame tanpa context.
func Detect(image []byte) (DetectionResult, error) {
	return DetectFrame(context.Background(), image)
}

// detectImageMIME mendeteksi tipe gambar dari magic bytes.
func detectImageMIME(data []byte) string {
	if len(data) < 8 {
		return ""
	}
	if data[0] == 0xFF && data[1] == 0xD8 {
		return "image/jpeg"
	}
	if len(data) >= 8 && data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 {
		return "image/png"
	}
	// Coba decode via image package sebagai fallback.
	if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
		return "image/jpeg"
	}
	if _, err := png.Decode(bytes.NewReader(data)); err == nil {
		return "image/png"
	}
	if _, f, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		switch f {
		case "jpeg":
			return "image/jpeg"
		case "png":
			return "image/png"
		}
	}
	return ""
}

// OpenRouter fallback tidak digunakan; disediakan agar impor tetap bermakna.
var _ = chatbot.NewFromEnv
