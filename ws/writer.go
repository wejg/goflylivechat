package ws

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"goflylivechat/models"
)

var (
	errDisconnected = errors.New("connection closed")
	errQueueFull    = errors.New("socket send queue full")
	slowDisconnects atomic.Uint64
	writeFailures   atomic.Uint64
)

type frame struct {
	data []byte
	last bool
}

// StartWriter starts one FIFO per connection before publishing it in the registry.
func (u *User) StartWriter(visitor bool) func() {
	size := 512 // Agents receive the entire team's broadcasts.
	if visitor {
		size = 32
	}
	u.out = make(chan frame, size)
	u.done = make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer u.disconnect()
		for {
			select {
			case <-u.done:
				return
			case packet := <-u.out:
				// Check at delivery time: a queued reply may outlive its App session.
				if u.AppSessionHash != "" && !models.AppSessionLeaseValid(u.AppSessionHash) {
					return
				}
				_ = u.Conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
				if err := u.Conn.WriteMessage(websocket.TextMessage, packet.data); err != nil {
					writeFailures.Add(1)
					return
				}
				if packet.last {
					return
				}
			}
		}
	}()
	return func() {
		u.disconnect()
		<-stopped
	}
}

func (u *User) disconnect() {
	u.stopOnce.Do(func() {
		close(u.done)
		_ = u.Conn.Close()
	})
}

// Never block an HTTP handler or another socket behind a slow reader.
// Reconnect reloads persisted history instead of silently skipping a frame.
func (u *User) enqueue(packet frame) error {
	if u == nil || u.Conn == nil || u.out == nil {
		return errDisconnected
	}
	select {
	case <-u.done:
		return errDisconnected
	default:
	}
	select {
	case u.out <- packet:
		return nil
	default:
		slowDisconnects.Add(1)
		u.disconnect()
		return errQueueFull
	}
}

func WriteTo(u *User, data []byte) error {
	return u.enqueue(frame{data: data})
}

func WriteJSON(u *User, msg TypeMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return WriteTo(u, data)
}

// The writer closes the socket only after sending the terminal event.
func (u *User) CloseWith(kind string) error {
	data, err := json.Marshal(TypeMessage{Type: kind, Data: u.Id})
	if err != nil {
		return err
	}
	return u.enqueue(frame{data: data, last: true})
}
