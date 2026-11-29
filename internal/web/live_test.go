package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
	"github.com/Cypher-CP0/atlas/internal/store"
	"github.com/gorilla/websocket"
)

func TestLiveUpdatesObserveImportsFromAnotherConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := filepath.Join(t.TempDir(), "inventory.sqlite")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	importer, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer importer.Close()
	server := httptest.NewUnstartedServer(nil)
	host := server.Listener.Addr().String()
	server.Config.Handler = New(ctx, db, host)
	server.Start()
	defer server.Close()

	endpoint := "ws://" + host + "/api/live"
	foreign, rejected, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Origin": {"http://other.test"}})
	if foreign != nil {
		foreign.Close()
	}
	if rejected != nil {
		defer rejected.Body.Close()
	}
	if err == nil || rejected == nil || rejected.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin WebSocket was not rejected with 403: %v", err)
	}
	conn, response, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Origin": {"http://" + host}})
	if err != nil {
		if response != nil {
			response.Body.Close()
		}
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var message revisionMessage
	if err := conn.ReadJSON(&message); err != nil || message.Revision != 0 {
		t.Fatalf("initial revision = %+v, error = %v", message, err)
	}
	run, err := importer.Save(ctx, inventory.Sample())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.ReadJSON(&message); err != nil || message.Revision != run.ID {
		t.Fatalf("updated revision = %+v, want %d, error = %v", message, run.ID, err)
	}

	cancel()
	if err := conn.ReadJSON(&message); !websocket.IsCloseError(err, websocket.CloseGoingAway) {
		t.Fatalf("expected shutdown close frame, got %v", err)
	}
}
