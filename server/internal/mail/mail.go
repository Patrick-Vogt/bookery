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
	"time"
)

// Config describes the SMTP account. Security is "starttls", "tls" or "none".
type Config struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

// Message is one mail. Attachment is a file path and may be empty.
type Message struct {
	To, Subject, Body          string
	Attachment, AttachmentName string
}

// Send delivers m. The caller must have validated the addresses.
func Send(ctx context.Context, c Config, m Message) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	conn, err := (&net.Dialer{Timeout: 20 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return fmt.Errorf("connect to mail server: %w", err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.Security == "tls" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return fmt.Errorf("talk to mail server: %w", err)
	}
	defer client.Close()

	if c.Security == "starttls" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("start TLS: %w", err)
		}
	}
	if c.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return fmt.Errorf("sign in to mail server: %w", err)
		}
	}
	if err := client.Mail(c.From); err != nil {
		return fmt.Errorf("sender rejected: %w", err)
	}
	if err := client.Rcpt(m.To); err != nil {
		return fmt.Errorf("recipient rejected: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if err := write(w, c.From, m); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("message rejected: %w", err)
	}
	// The message is accepted at this point; a failing QUIT doesn't matter.
	_ = client.Quit()
	return nil
}

func write(out io.Writer, from string, m Message) error {
	bw := bufio.NewWriter(out)
	mw := multipart.NewWriter(bw)
	fmt.Fprintf(bw, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n\r\n",
		from, m.To, mime.QEncoding.Encode("utf-8", m.Subject), time.Now().Format(time.RFC1123Z), mw.Boundary())

	text, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(text, m.Body+"\r\n"); err != nil {
		return err
	}

	if m.Attachment != "" {
		f, err := os.Open(m.Attachment)
		if err != nil {
			return err
		}
		defer f.Close()
		kind := "application/epub+zip"
		if len(m.AttachmentName) > 4 && m.AttachmentName[len(m.AttachmentName)-4:] == ".pdf" {
			kind = "application/pdf"
		}
		part, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType(kind, map[string]string{"name": m.AttachmentName})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": m.AttachmentName})},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return err
		}
		lines := &wrapper{w: part}
		enc := base64.NewEncoder(base64.StdEncoding, lines)
		if _, err := io.Copy(enc, f); err != nil {
			return err
		}
		if err := enc.Close(); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return err
	}
	return bw.Flush()
}

// wrapper breaks base64 output into 76-character lines.
type wrapper struct {
	w   io.Writer
	col int
}

func (l *wrapper) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		n := min(76-l.col, len(p))
		if _, err := l.w.Write(p[:n]); err != nil {
			return 0, err
		}
		p, l.col = p[n:], l.col+n
		if l.col == 76 {
			if _, err := io.WriteString(l.w, "\r\n"); err != nil {
				return 0, err
			}
			l.col = 0
		}
	}
	return total, nil
}
