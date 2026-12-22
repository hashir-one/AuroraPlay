package notify

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMailerNormalizeAndHeaderSanitize(t *testing.T) {
	if got := NormalizeAppPassword("abcd efgh ijkl mnop"); got != "abcdefghijklmnop" {
		t.Fatalf("expected spaces stripped, got %q", got)
	}
	if got := SanitizeHeader("Hello\r\nBcc: evil@example.com"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("CRLF leaked in header: %q", got)
	}
	rec := ParseRecipients("a@example.com, b@example.com; A@example.com\nnotanemail")
	if len(rec) != 2 {
		t.Fatalf("expected 2 deduplicated valid recipients, got %v", rec)
	}
}

func TestMailerSendSyncMockSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	receivedCh := make(chan string, 1)
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		_, _ = conn.Write([]byte("220 mock.local ESMTP ready\r\n"))
		var dataBuf strings.Builder
		inData := false
		for {
			line, rErr := r.ReadString('\n')
			if rErr != nil {
				break
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					_, _ = conn.Write([]byte("250 2.0.0 queued\r\n"))
					receivedCh <- dataBuf.String()
					continue
				}
				dataBuf.WriteString(line)
				continue
			}
			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				_, _ = conn.Write([]byte("250-mock.local\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "RCPT TO:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case upper == "DATA":
				inData = true
				_, _ = conn.Write([]byte("354 Start mail input\r\n"))
			case upper == "QUIT":
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	m := NewMailer(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	steps, sErr := m.SendSync(ctx, Config{
		Enabled:       true,
		Host:          "127.0.0.1",
		Port:          port,
		TLSMode:       "starttls",
		FromName:      "AuroraPlay\r\nEvil",
		FromEmail:     "alerts@example.com",
		Recipients:    []string{"ops@example.com"},
		SubjectPrefix: "[AuroraPlay]",
		BrandName:     "AuroraPlay",
	}, EmailMessage{
		Event:       "user_signup",
		Badge:       "NEW SIGNUP",
		BadgeColor:  "brand",
		Title:       "Zara <script> joined",
		Subtitle:    "New registered viewer",
		Rows:        [][2]string{{"Username", "@zara.k"}},
		SubjectBody: "New User Signup: @zara.k\r\nInjected: 1",
	})
	if sErr != nil {
		t.Fatalf("SendSync failed: %v (steps=%+v)", sErr, steps)
	}
	if len(steps) < 4 {
		t.Fatalf("expected diagnostic steps, got %+v", steps)
	}
	raw := <-receivedCh
	htmlPart := raw
	if idx := strings.Index(raw, "Content-Type: text/html"); idx >= 0 {
		htmlPart = raw[idx:]
	}
	if strings.Contains(htmlPart, "<script>") {
		t.Fatalf("expected HTML escaping of script tags, got:\n%s", htmlPart)
	}
	if !strings.Contains(htmlPart, "&lt;script&gt;") {
		t.Fatalf("expected escaped script tag in HTML body, got:\n%s", htmlPart)
	}
	if strings.Contains(raw, "\r\nInjected: 1") {
		t.Fatalf("header injection leaked into SMTP payload")
	}
	if logs := m.Logs(); len(logs) != 1 || !logs[0].OK {
		t.Fatalf("expected 1 OK delivery log, got %+v", logs)
	}
}
