package mailer

import (
	"bytes"
	"crypto/tls"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"learnflow_backend/internal/shared/validator"
	texttemplate "text/template"
	"time"

	"gopkg.in/mail.v2"
)

// Mailer sends transactional emails via SMTP.
type Mailer struct {
	dialer *mail.Dialer
	sender string
}

// localSMTPHosts are the development servers, which speak plain SMTP.
var localSMTPHosts = map[string]bool{"localhost": true, "127.0.0.1": true, "mailpit": true, "stub": true}

// New returns a Mailer configured with the given SMTP credentials.
func New(port int, host, username, password, sender string) *Mailer {
	dialer := mail.NewDialer(host, port, username, password)
	dialer.Timeout = 1 * time.Minute
	// A remote server must offer STARTTLS, otherwise credentials and one-time links would travel in clear text.
	if !localSMTPHosts[host] {
		dialer.StartTLSPolicy = mail.MandatoryStartTLS
	}
	return &Mailer{
		dialer: dialer,
		sender: sender,
	}
}

// CCUser holds the recipient's email and display name for outgoing emails.
type CCUser struct {
	Mail     string `json:"email"`
	Username string `json:"username"`
}

// Send renders the given email template and delivers it to ccUser via SMTP in a single attempt.
// Callers that need retry semantics (e.g. EmailWorker) wrap this call with their own retry logic.
func (m Mailer) Send(templateFile string, data any, ccUser CCUser, attachmentList []string) error {
	if ccUser.Mail == "" || !validator.MatchesEmail(ccUser.Mail) {
		return fmt.Errorf("mailer.Send: invalid recipient address")
	}

	subject, plainBody, htmlBody, err := renderEmail(templateFile, data)
	if err != nil {
		return fmt.Errorf("mailer.Send: %w", err)
	}

	msg := mail.NewMessage()
	msg.SetHeader("To", ccUser.Mail)
	msg.SetHeader("From", m.sender)
	msg.SetHeader("Subject", subject)
	msg.SetBody("text/plain", plainBody)
	msg.AddAlternative("text/html", htmlBody)

	for _, path := range attachmentList {
		msg.Attach(path)
	}

	m.dialer.TLSConfig = &tls.Config{
		ServerName: m.dialer.Host,
		MinVersion: tls.VersionTLS12,
	}

	if err := m.dialer.DialAndSend(msg); err != nil {
		return fmt.Errorf("mailer.Send: %w", err)
	}
	return nil
}

//go:embed templates
var templateFS embed.FS

// renderEmail runs subject and plainBody through text/template (no HTML escaping in plain text) and htmlBody through html/template.
func renderEmail(templateFile string, data any) (subject, plainBody, htmlBody string, err error) {
	textTmpl, err := texttemplate.New("email").Option("missingkey=error").ParseFS(templateFS, "templates/"+templateFile)
	if err != nil {
		return "", "", "", fmt.Errorf("mailer.renderEmail: parse text template: %w", err)
	}

	htmlTmpl, err := htmltemplate.New("email").Option("missingkey=error").ParseFS(templateFS, "templates/"+templateFile)
	if err != nil {
		return "", "", "", fmt.Errorf("mailer.renderEmail: parse html template: %w", err)
	}

	var buf bytes.Buffer
	if err = textTmpl.ExecuteTemplate(&buf, "subject", data); err != nil {
		return "", "", "", fmt.Errorf("mailer.renderEmail execute subject: %w", err)
	}
	subject = buf.String()

	buf.Reset()
	if err = textTmpl.ExecuteTemplate(&buf, "plainBody", data); err != nil {
		return "", "", "", fmt.Errorf("mailer.renderEmail execute plainBody: %w", err)
	}
	plainBody = buf.String()

	buf.Reset()
	if err = htmlTmpl.ExecuteTemplate(&buf, "htmlBody", data); err != nil {
		return "", "", "", fmt.Errorf("mailer.renderEmail execute htmlBody: %w", err)
	}
	htmlBody = buf.String()

	return subject, plainBody, htmlBody, nil
}
