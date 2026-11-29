package web

import (
	"context"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Cypher-CP0/atlas/internal/store"
	"github.com/gorilla/websocket"
)

const (
	maxLiveConnections = 16
	pollInterval       = time.Second
	pingInterval       = 20 * time.Second
	pongTimeout        = 40 * time.Second
	writeTimeout       = 3 * time.Second
)

var liveUpgrader = websocket.Upgrader{
	HandshakeTimeout: 5 * time.Second,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		return origin == "" || origin == "http://"+r.Host
	},
}

type liveUpdates struct {
	db       *store.Store
	shutdown context.Context
	active   atomic.Int32
}

type revisionMessage struct {
	Revision int64 `json:"revision"`
}

func (u *liveUpdates) serve(w http.ResponseWriter, r *http.Request) {
	active := u.active.Add(1)
	defer u.active.Add(-1)
	if active > maxLiveConnections || u.shutdown.Err() != nil {
		http.Error(w, "Live updates unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, err := liveUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	conn.SetReadLimit(256)
	if err := conn.SetReadDeadline(time.Now().Add(pongTimeout)); err != nil {
		return
	}
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongTimeout))
	})
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		// Reading services control frames. Application data ends this write-only session.
		_, _, _ = conn.NextReader()
	}()

	var previous int64 = -1
	poll := time.NewTicker(pollInterval)
	defer poll.Stop()
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	if !u.sendRevision(r.Context(), conn, &previous) {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-u.shutdown.Done():
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseGoingAway, "Atlas is shutting down"), time.Now().Add(writeTimeout))
			return
		case <-readDone:
			return
		case <-poll.C:
			if !u.sendRevision(r.Context(), conn, &previous) {
				return
			}
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				return
			}
		}
	}
}

func (u *liveUpdates) sendRevision(ctx context.Context, conn *websocket.Conn, previous *int64) bool {
	timeout, cancel := context.WithTimeout(ctx, pollInterval)
	defer cancel()
	revision, err := u.db.Revision(timeout)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("read inventory revision: %v", err)
		}
		return false
	}
	if revision == *previous {
		return true
	}
	*previous = revision
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return false
	}
	return conn.WriteJSON(revisionMessage{Revision: revision}) == nil
}
