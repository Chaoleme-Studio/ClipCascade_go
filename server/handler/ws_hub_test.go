package handler

import (
	"net"
	"net/http"
	"testing"
	"time"

	fws "github.com/fasthttp/websocket"
	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"

	"github.com/clipcascade/pkg/protocol"
)

func TestWSHubBroadcastDeliversToOtherClientAndHandlesPing(t *testing.T) {
	hub := NewWSHub()
	app := fiber.New()
	app.Use("/clipsocket", func(c *fiber.Ctx) error {
		c.Locals("username", "alice")
		return c.Next()
	})
	app.Get("/clipsocket", websocket.New(func(c *websocket.Conn) {
		hub.HandleWebSocket(c)
	}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	defer func() { _ = app.Shutdown() }()

	wsURL := "ws://" + ln.Addr().String() + "/clipsocket"
	dialAndHandshake := func() *fws.Conn {
		t.Helper()
		conn, _, err := fws.DefaultDialer.Dial(wsURL, http.Header{})
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		if err := conn.WriteMessage(fws.TextMessage, protocol.ConnectFrame("1.1", "localhost").Encode()); err != nil {
			t.Fatalf("send CONNECT: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read CONNECTED: %v", err)
		}
		frame, err := protocol.ParseFrame(msg)
		if err != nil || frame.Command != "CONNECTED" {
			t.Fatalf("unexpected frame: %v %+v", err, frame)
		}
		if err := conn.WriteMessage(fws.TextMessage, protocol.SubscribeFrame("sub-0", "/user/queue/cliptext").Encode()); err != nil {
			t.Fatalf("send SUBSCRIBE: %v", err)
		}
		return conn
	}

	c1 := dialAndHandshake()
	defer c1.Close()
	c2 := dialAndHandshake()
	defer c2.Close()

	// Continuously pump reads on c2 so control frames (Pong) and data frames (MESSAGE)
	// are both processed regardless of arrival order under load.
	pongCh := make(chan struct{}, 1)
	msgCh := make(chan []byte, 4)
	c2.SetPongHandler(func(string) error {
		select {
		case pongCh <- struct{}{}:
		default:
		}
		return nil
	})
	go func() {
		for {
			_ = c2.SetReadDeadline(time.Now().Add(3 * time.Second))
			_, data, err := c2.ReadMessage()
			if err != nil {
				return
			}
			msgCh <- data
		}
	}()

	if err := c2.WriteControl(fws.PingMessage, []byte("hb"), time.Now().Add(time.Second)); err != nil {
		t.Fatalf("send ping: %v", err)
	}

	kuaishou := `{"type":"text","payload":"https://www.kuaishou.com/profile/3xdwjy4mhdg3zac?source=PROFILE"}`
	if err := c1.WriteMessage(fws.TextMessage, protocol.SendFrame("/app/cliptext", kuaishou).Encode()); err != nil {
		t.Fatalf("send clip: %v", err)
	}

	var received []byte
	select {
	case received = <-msgCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for broadcast MESSAGE on c2")
	}

	frame, err := protocol.ParseFrame(received)
	if err != nil || frame.Command != "MESSAGE" || frame.Body != kuaishou {
		t.Fatalf("unexpected delivered frame: err=%v frame=%+v", err, frame)
	}

	select {
	case <-pongCh:
	case <-time.After(3 * time.Second):
		t.Fatal("expected pong reply from server ping handler")
	}
}
