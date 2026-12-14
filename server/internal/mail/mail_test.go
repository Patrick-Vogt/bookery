package mail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net"
	netmail "net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSMTP accepts one message and hands it back.
func fakeSMTP(t *testing.T) (port int, data <-chan string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	out := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		io.WriteString(c, "220 test\r\n")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "DATA"):
				io.WriteString(c, "354 go\r\n")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				out <- b.String()
				io.WriteString(c, "250 ok\r\n")
			case strings.HasPrefix(line, "QUIT"):
				io.WriteString(c, "221 bye\r\n")
				return
			default:
				io.WriteString(c, "250 ok\r\n")
			}
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, out
}

func TestSendAttachment(t *testing.T) {
	want := bytes.Repeat([]byte("kindle"), 1000)
	file := filepath.Join(t.TempDir(), "book")
	if err := os.WriteFile(file, want, 0o600); err != nil {
		t.Fatal(err)
	}
	port, data := fakeSMTP(t)
	err := Send(context.Background(), Config{Host: "127.0.0.1", Port: port, Security: "none", From: "a@example.test"},
		Message{To: "b@kindle.test", Subject: "Café", Body: "hi", Attachment: file, AttachmentName: "Café.epub"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(<-data))
	if err != nil {
		t.Fatal(err)
	}
	_, boundary, _ := strings.Cut(msg.Header.Get("Content-Type"), `boundary="`)
	mr := multipart.NewReader(msg.Body, strings.TrimSuffix(boundary, `"`))
	if _, err := mr.NextPart(); err != nil {
		t.Fatal(err)
	}
	part, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if part.FileName() != "Café.epub" {
		t.Errorf("file name %q", part.FileName())
	}
	got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("attachment differs: %v", err)
	}
}
