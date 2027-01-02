package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

type webHookData struct {
	IPs  []string
	User string
	Hash string
}

func (app *booksingApp) notifyDownload(r *http.Request) {
	d := webHookData{IPs: getIPFromRequest(r), User: getUserFromRequest(r), Hash: r.URL.Query().Get("hash")}

	jsonData, err := json.Marshal(d)
	if err != nil {
		slog.Error("Failed to parse JSON", "error", err)
		return
	}

	request, err := http.NewRequest("POST", app.cfg.WebHookURL, bytes.NewBuffer(jsonData))
	if err != nil {
		slog.Error("Failed to make new request", "error", err)
		return
	}
	request.Header.Set("Content-Type", "application/json; charset=UTF-8")

	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		slog.Error("Download webhook request failed")
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		slog.Warn("Download webhook returned an error", "status", response.StatusCode)
	}
}
