// Package alert implements threshold evaluation and email notification for the
// network quality monitor.
package alert

import (
	"fmt"
	"log"
	"net/smtp"
	"strings"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// Notifier sends alert emails via SMTP.
type Notifier struct {
	config config.SMTPConfig
}

// NewNotifier creates a Notifier using the given SMTP configuration.
func NewNotifier(cfg config.SMTPConfig) *Notifier {
	return &Notifier{config: cfg}
}

// Send composes and delivers an alert email for the given AlertMessage.
// It retries up to 3 times with a 60-second delay between attempts on SMTP
// errors. Each retry and the final failure are logged.
func (n *Notifier) Send(alert types.AlertMessage) error {
	const maxAttempts = 3
	const retryDelay = 60 * time.Second

	subject := fmt.Sprintf("Network Quality Alert: %d threshold(s) breached", len(alert.Breaches))
	body := buildEmailBody(alert)

	msg := buildRawMessage(n.config.Sender, n.config.Recipient, subject, body)

	addr := fmt.Sprintf("%s:%d", n.config.Host, n.config.Port)

	var auth smtp.Auth
	if n.config.Username != "" {
		auth = smtp.PlainAuth("", n.config.Username, n.config.Password, n.config.Host)
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := smtp.SendMail(addr, auth, n.config.Sender, []string{n.config.Recipient}, []byte(msg))
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt < maxAttempts {
			log.Printf("alert: SMTP send attempt %d/%d failed: %v — retrying in %s",
				attempt, maxAttempts, err, retryDelay)
			time.Sleep(retryDelay)
		}
	}

	log.Printf("alert: SMTP send failed after %d attempts: %v", maxAttempts, lastErr)
	return fmt.Errorf("alert: failed to send email after %d attempts: %w", maxAttempts, lastErr)
}

// buildEmailBody constructs the plain-text body of the alert email.
func buildEmailBody(alert types.AlertMessage) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Network quality alert triggered at %s (UTC)\n\n",
		alert.ProbeTimestamp.UTC().Format(time.RFC3339)))
	sb.WriteString("The following thresholds were breached:\n\n")
	for _, b := range alert.Breaches {
		sb.WriteString(fmt.Sprintf("  Metric:     %s\n", b.Metric))
		sb.WriteString(fmt.Sprintf("  Measured:   %.2f\n", b.Measured))
		sb.WriteString(fmt.Sprintf("  Threshold:  %.2f\n", b.Threshold))
		sb.WriteString("\n")
	}
	return sb.String()
}

// buildRawMessage formats a minimal RFC 2822 email message.
func buildRawMessage(from, to, subject, body string) string {
	return fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\n%s", from, to, subject, body)
}
