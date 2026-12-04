package channel

import (
	"bufio"
	"mime"
	"net"
	"net/mail"
	"os"
	"strings"
	"testing"
)

// fakeSMTP accepts one mail over plain SMTP with AUTH PLAIN and returns it.
func fakeSMTP(t *testing.T) (int, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		defer ln.Close()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		w := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		w("220 fake")
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				w("250-fake")
				w("250 AUTH PLAIN")
			case strings.HasPrefix(cmd, "AUTH"):
				w("235 ok")
			case strings.HasPrefix(cmd, "DATA"):
				w("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || strings.TrimRight(l, "\r\n") == "." {
						break
					}
					data.WriteString(l)
				}
				got <- data.String()
				w("250 queued")
			case strings.HasPrefix(cmd, "QUIT"):
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

func TestVerifyMailIsChineseWithTheCodeInTheSubject(t *testing.T) {
	// the template is read from utils/templates relative to the program
	if err := os.Chdir(".."); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir("channel") })

	port, got := fakeSMTP(t)
	c := &SystemConfig{}
	c.General.Title = "CoAI"
	c.Mail = mailState{Host: "127.0.0.1", Port: port, Username: "bot@example.com", Password: "app-password", From: "bot@example.com"}
	if err := c.SendVerifyMail("user@qq.com", "123456"); err != nil {
		t.Fatal(err)
	}
	raw := <-got
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	subject, _ := dec.DecodeHeader(msg.Header.Get("Subject"))
	if subject != "【CoAI】验证码：123456" {
		t.Fatalf("subject: %q", subject)
	}
	from, _ := dec.DecodeHeader(msg.Header.Get("From"))
	if !strings.Contains(from, "CoAI") || !strings.Contains(from, "<bot@example.com>") {
		t.Fatalf("from: %q", from)
	}
	if ct := msg.Header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/alternative") {
		t.Fatalf("content type: %q", ct)
	}
	if !strings.Contains(raw, "text/plain") || !strings.Contains(raw, "text/html") || strings.Count(raw, "123456") < 2 {
		t.Fatalf("parts or code missing:\n%s", raw)
	}
	if strings.Contains(raw, "googlefonts") || strings.Contains(raw, "<img") || strings.Contains(raw, "OTP") {
		t.Fatal("no remote fonts, images or English template any more")
	}
}
