package tools

import (
	"net"
	"strings"
	"testing"
)

func TestSendSmtp(t *testing.T) {
	// Exercise error propagation without using a real account or sending mail.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("554 local test rejection\r\n"))
	}()
	err = SendSmtp(listener.Addr().String(), "sender@example.invalid", "", []string{"recipient@example.invalid"}, "test", "test")
	if err == nil || !strings.Contains(err.Error(), "local test rejection") {
		t.Fatalf("SMTP rejection was not returned: %v", err)
	}
}
