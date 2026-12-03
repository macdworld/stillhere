package main

import (
	"log"
	"net/http"
	"os"
	"strings"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	// Public base URL used in emails and on the dashboard. No trailing slash.
	baseURL := strings.TrimSuffix(strings.TrimSpace(os.Getenv("BASE_URL")), "/")
	if baseURL == "" {
		baseURL = "http://localhost:" + port
	}

	store, err := OpenStore(dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer store.Close()
	_ = store.DeleteExpiredSessions()

	mailer := MailerFromEnv()
	switch {
	case mailer.APIKey != "":
		log.Printf("email enabled via Brevo API (api.brevo.com)")
	case mailer.Enabled:
		log.Printf("email enabled via %s:%d", mailer.Host, mailer.Port)
	default:
		log.Printf("email not configured (set BREVO_API_KEY or SMTP_HOST to enable); email actions will be logged instead")
	}

	a := &app{store: store, mailer: mailer, baseURL: baseURL}
	stop := make(chan struct{})
	go runScheduler(store, mailer, baseURL, stop)

	log.Printf("StillHere listening on :%s (data: %s)", port, dataDir)
	if err := http.ListenAndServe(":"+port, a.routes()); err != nil {
		log.Fatalf("server: %v", err)
	}
}
