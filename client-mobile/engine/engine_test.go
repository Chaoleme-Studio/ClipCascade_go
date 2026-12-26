package engine

import (
	"net/http"
	"net/http/httptest"
	"testing"

	pkgcrypto "github.com/clipcascade/pkg/crypto"
	"github.com/clipcascade/pkg/protocol"
)

type recordingCallback struct {
	payload     string
	payloadType string
	fileName    string
	lastStatus  string
}

func (c *recordingCallback) OnMessage(payload string, payloadType string, fileName string) {
	c.payload = payload
	c.payloadType = payloadType
	c.fileName = fileName
}

func TestHandleIncomingDataPreservesEagerFileName(t *testing.T) {
	callback := &recordingCallback{}
	engine := &Engine{callback: callback}
	data, err := (&protocol.ClipboardData{
		Type:     "file_eager",
		Payload:  "ZmlsZQ==",
		FileName: "report.pdf",
	}).Encode()
	if err != nil {
		t.Fatalf("encode eager file message: %v", err)
	}

	engine.handleIncomingData(string(data))

	if callback.payloadType != "file_eager" || callback.fileName != "report.pdf" {
		t.Fatalf("unexpected callback metadata: type=%q filename=%q", callback.payloadType, callback.fileName)
	}
}

func (c *recordingCallback) OnStatusChange(status string) {
	c.lastStatus = status
}

func TestHandleIncomingDataAcceptsPlainServerControlMessageWithE2EEEnabled(t *testing.T) {
	callback := &recordingCallback{}
	engine := &Engine{e2ee: true, encKey: []byte("01234567890123456789012345678901"), callback: callback}
	data, err := (&protocol.ClipboardData{Type: "file_request", Payload: "{\"deferred_id\":\"abc\"}"}).Encode()
	if err != nil {
		t.Fatalf("encode control message: %v", err)
	}

	engine.handleIncomingData(string(data))

	if callback.payloadType != "file_request" || callback.payload != "{\"deferred_id\":\"abc\"}" {
		t.Fatalf("unexpected callback: type=%q payload=%q", callback.payloadType, callback.payload)
	}
}

func TestHandleIncomingDataStillDecryptsEncryptedClipboardMessage(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	callback := &recordingCallback{}
	engine := &Engine{e2ee: true, encKey: key, callback: callback}
	data, err := (&protocol.ClipboardData{Type: "text", Payload: "secret"}).Encode()
	if err != nil {
		t.Fatalf("encode clipboard message: %v", err)
	}
	encrypted, err := pkgcrypto.Encrypt(key, data)
	if err != nil {
		t.Fatalf("encrypt clipboard message: %v", err)
	}
	body, err := pkgcrypto.EncodeToJSONString(encrypted)
	if err != nil {
		t.Fatalf("encode encrypted envelope: %v", err)
	}

	engine.handleIncomingData(body)

	if callback.payloadType != "text" || callback.payload != "secret" {
		t.Fatalf("unexpected callback: type=%q payload=%q", callback.payloadType, callback.payload)
	}
}

func TestHandleIncomingDataReportsE2EEMismatchWhenLocalDisabled(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	callback := &recordingCallback{}
	engine := &Engine{e2ee: false, callback: callback}
	data, _ := (&protocol.ClipboardData{Type: "text", Payload: "hello"}).Encode()
	encrypted, _ := pkgcrypto.Encrypt(key, data)
	body, _ := pkgcrypto.EncodeToJSONString(encrypted)

	engine.handleIncomingData(body)

	if callback.payload != "" {
		t.Fatalf("expected encrypted payload to be rejected, got %q", callback.payload)
	}
	if callback.lastStatus != "e2ee_mismatch" {
		t.Fatalf("expected e2ee_mismatch status, got %q", callback.lastStatus)
	}
}

func TestHandleIncomingDataReportsE2EEErrorOnWrongKey(t *testing.T) {
	senderKey := []byte("01234567890123456789012345678901")
	receiverKey := []byte("abcdefghijklmnopqrstuvwxyz123456")
	callback := &recordingCallback{}
	engine := &Engine{e2ee: true, encKey: receiverKey, callback: callback}
	data, _ := (&protocol.ClipboardData{Type: "text", Payload: "hello"}).Encode()
	encrypted, _ := pkgcrypto.Encrypt(senderKey, data)
	body, _ := pkgcrypto.EncodeToJSONString(encrypted)

	engine.handleIncomingData(body)

	if callback.payload != "" {
		t.Fatalf("expected undecryptable payload to be dropped, got %q", callback.payload)
	}
	if callback.lastStatus != "e2ee_error" {
		t.Fatalf("expected e2ee_error status, got %q", callback.lastStatus)
	}
}

func TestDeriveKeyRejectsNonOKHTTPResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer server.Close()

	e := NewEngine(server.URL, "alice", "secret", true)
	if err := e.deriveKey(); err == nil {
		t.Fatal("expected deriveKey to fail on HTTP 401")
	}
}
