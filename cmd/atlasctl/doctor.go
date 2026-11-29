package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/Cypher-CP0/atlas/internal/diagnostics"
	"github.com/Cypher-CP0/atlas/internal/store"
)

type databaseCheck struct {
	store.Diagnostics
	Error string `json:"error,omitempty"`
}

type dashboardCheck struct {
	Address string                 `json:"address"`
	Health  *diagnostics.Dashboard `json:"health,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

func doctor(ctx context.Context, path string, port int, timeout time.Duration, out io.Writer) error {
	if port < 0 || port > 65535 {
		return errors.New("--port must be between 0 and 65535")
	}
	if timeout <= 0 {
		return errors.New("--timeout must be a positive duration")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	report := struct {
		OK        bool            `json:"ok"`
		Database  databaseCheck   `json:"database"`
		Dashboard *dashboardCheck `json:"dashboard,omitempty"`
	}{OK: true}
	database, err := store.Inspect(ctx, path)
	report.Database.Diagnostics = database
	if err != nil {
		report.OK = false
		report.Database.Error = err.Error()
	}
	if port != 0 {
		report.Dashboard = &dashboardCheck{Address: "http://127.0.0.1:" + strconv.Itoa(port)}
		dashboard, err := diagnostics.InspectDashboard(ctx, port)
		if err != nil {
			report.OK = false
			report.Dashboard.Error = err.Error()
		} else {
			report.Dashboard.Health = &dashboard
		}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}
	if !report.OK {
		return errors.New("one or more diagnostic checks failed")
	}
	return nil
}
