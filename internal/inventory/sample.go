package inventory

func Sample() Snapshot {
	return Snapshot{
		Version: Version,
		Program: "example",
		Source:  "Sample inventory",
		Nodes: []Node{
			{ID: "domain", Kind: Domain, Label: "atlas.test", Attributes: map[string]string{"owner": "Platform"}},
			{ID: "portal", Kind: Subdomain, Label: "portal.atlas.test"},
			{ID: "status", Kind: Subdomain, Label: "status.atlas.test"},
			{ID: "primary-ip", Kind: IP, Label: "192.0.2.10"},
			{ID: "status-ip", Kind: IP, Label: "192.0.2.11"},
			{ID: "https-port", Kind: Port, Label: "443/tcp"},
			{ID: "status-port", Kind: Port, Label: "443/tcp"},
			{ID: "portal-service", Kind: HTTP, Label: "Portal service", Attributes: map[string]string{"url": "https://portal.atlas.test"}},
			{ID: "status-service", Kind: HTTP, Label: "Status service", Attributes: map[string]string{"url": "https://status.atlas.test"}},
			{ID: "proxy", Kind: Technology, Label: "Reverse proxy"},
			{ID: "status-endpoint", Kind: Endpoint, Label: "/health", Attributes: map[string]string{"method": "GET"}},
			{ID: "owner-review", Kind: Finding, Label: "Assign a service owner", Attributes: map[string]string{"severity": "info"}},
		},
		Edges: []Edge{
			{From: "domain", To: "portal", Kind: "contains"},
			{From: "domain", To: "status", Kind: "contains"},
			{From: "portal", To: "primary-ip", Kind: "resolves_to"},
			{From: "status", To: "status-ip", Kind: "resolves_to"},
			{From: "primary-ip", To: "https-port", Kind: "hosts"},
			{From: "status-ip", To: "status-port", Kind: "hosts"},
			{From: "https-port", To: "portal-service", Kind: "runs"},
			{From: "status-port", To: "status-service", Kind: "runs"},
			{From: "portal-service", To: "proxy", Kind: "detail"},
			{From: "status-service", To: "status-endpoint", Kind: "detail"},
			{From: "status-service", To: "owner-review", Kind: "detail"},
		},
	}.Sorted()
}
