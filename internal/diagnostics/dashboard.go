package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
)

const (
	ServiceName = "atlas"
	HealthPath  = "/api/health"
)

type Dashboard struct {
	Service  string `json:"service"`
	Revision int64  `json:"revision"`
}

// InspectDashboard checks the Atlas daemon on the selected loopback port.
func InspectDashboard(ctx context.Context, port int) (Dashboard, error) {
	if port < 1 || port > 65535 {
		return Dashboard{}, errors.New("dashboard port must be between 1 and 65535")
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+HealthPath, nil)
	if err != nil {
		return Dashboard{}, err
	}
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(req)
	if err != nil {
		return Dashboard{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Dashboard{}, fmt.Errorf("dashboard returned HTTP %d", response.StatusCode)
	}
	const maxBody = 4096
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return Dashboard{}, err
	}
	status := Dashboard{Revision: -1}
	if len(data) > maxBody || json.Unmarshal(data, &status) != nil || status.Service != ServiceName || status.Revision < 0 {
		return Dashboard{}, errors.New("invalid Atlas dashboard health response")
	}
	return status, nil
}
