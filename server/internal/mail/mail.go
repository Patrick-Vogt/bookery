// Package mail sends a message, optionally with one attachment, over SMTP.
package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"
)

// Ways to secure the connection to the mail server.
const (
	SecurityStartTLS = "starttls"
	SecurityTLS      = "tls"
	SecurityNone     = "none"
)

const (
	sendTimeout    = 3 * time.Minute
	dialTimeout    = 20 * time.Second
	base64LineSize = 76
)

// Config describes the SMTP account.
type Config struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"` // one of the Security constants
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

// Message is one mail.
type Message struct {
	To             string
	Subject        string
	Body           string
	Attachment     string // file path; empty sends none
	AttachmentName string // file name the recipient sees
}

// Send delivers message. The caller must have validated the addresses.
func Send(ctx context.Context, config Config, message Message) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	client, err := connect(ctx, config)
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Mail(config.From); err != nil {
		return fmt.Errorf("sender rejected: %w", err)
	}
	if err := client.Rcpt(message.To); err != nil {
		return fmt.Errorf("recipient rejected: %w", err)
	}
	body, err := client.Data()
	if err != nil {
		return err
	}
	if err := writeMessage(body, config.From, message); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := body.Close(); err != nil {
		return fmt.Errorf("message rejected: %w", err)
	}
	// The message is accepted at this point; a failing QUIT doesn't matter.
	_ = client.Quit()
	return nil
}

// connect opens a signed-in SMTP session. The context's deadline applies to the
// whole conversation, not only to dialling.
func connect(ctx context.Context, config Config) (*smtp.Client, error) {
	dialer := net.Dialer{Timeout: dialTimeout}
	address := net.JoinHostPort(config.Host, strconv.Itoa(config.Port))
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("connect to mail server: %w", err)
	}
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		if err := connection.SetDeadline(deadline); err != nil {
			_ = connection.Close()
			return nil, err
		}
	}

	tlsConfig := &tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12}
	if config.Security == SecurityTLS {
		connection = tls.Client(connection, tlsConfig)
	}
	client, err := smtp.NewClient(connection, config.Host)
	if err != nil {
		_ = connection.Close()
		return nil, fmt.Errorf("talk to mail server: %w", err)
	}
	if err := secureAndSignIn(client, config, tlsConfig); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func secureAndSignIn(client *smtp.Client, config Config, tlsConfig *tls.Config) error {
	if config.Security == SecurityStartTLS {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("start TLS: %w", err)
		}
	}
	if config.Username == "" {
		return nil
	}
	auth := smtp.PlainAuth("", config.Username, config.Password, config.Host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("sign in to mail server: %w", err)
	}
	return nil
}

// writeMessage writes the headers, the text and the attachment as MIME.
func writeMessage(destination io.Writer, from string, message Message) error {
	buffered := bufio.NewWriter(destination)
	parts := multipart.NewWriter(buffered)
	_, err := fmt.Fprintf(buffered,
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\n"+
			"Content-Type: multipart/mixed; boundary=%q\r\n\r\n",
		from,
		message.To,
		mime.QEncoding.Encode("utf-8", message.Subject),
		time.Now().Format(time.RFC1123Z),
		parts.Boundary())
	if err != nil {
		return err
	}

	text, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(text, message.Body+"\r\n"); err != nil {
		return err
	}
	if message.Attachment != "" {
		if err := writeAttachment(parts, message.Attachment, message.AttachmentName); err != nil {
			return err
		}
	}
	if err := parts.Close(); err != nil {
		return err
	}
	return buffered.Flush()
}

func writeAttachment(parts *multipart.Writer, path, name string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	contentType := "application/epub+zip"
	if strings.HasSuffix(name, ".pdf") {
		contentType = "application/pdf"
	}
	part, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {mime.FormatMediaType(contentType, map[string]string{"name": name})},
		"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return err
	}
	encoder := base64.NewEncoder(base64.StdEncoding, &lineWrapper{destination: part})
	if _, err := io.Copy(encoder, file); err != nil {
		return err
	}
	return encoder.Close()
}

// lineWrapper breaks base64 output into lines of the length MIME allows.
type lineWrapper struct {
	destination io.Writer
	column      int
}

func (w *lineWrapper) Write(data []byte) (int, error) {
	total := len(data)
	for len(data) > 0 {
		count := min(base64LineSize-w.column, len(data))
		if _, err := w.destination.Write(data[:count]); err != nil {
			return 0, err
		}
		data, w.column = data[count:], w.column+count
		if w.column == base64LineSize {
			if _, err := io.WriteString(w.destination, "\r\n"); err != nil {
				return 0, err
			}
			w.column = 0
		}
	}
	return total, nil
}
