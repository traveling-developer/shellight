package gateway

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

// Service is an HTTP service of a sandbox that the gateway exposes.
type Service struct {
	// Name is the service name within the sandbox; empty for the sandbox's
	// unnamed endpoint.
	Name string
	// URL is where the gateway serves it, with the gateway's external port
	// as openshell service list shows it; empty if the gateway has none.
	URL string
}

// fetchServices reads the exposed services of all sandboxes in one call.
func fetchServices(ctx context.Context, sdk v1.ClientInterface) ([]*v1.ServiceEndpoint, error) {
	eps, err := sdk.Services().ListAll(ctx, "", "", v1.ListOptions{AllWorkspaces: true})
	if err != nil {
		return nil, fmt.Errorf("services: %w", err)
	}
	return eps, nil
}

// attachServices gives each sandbox its services from eps, sorted by name.
// gatewayEndpoint is the gateway's endpoint in the CLI config; services of
// sandboxes not in sbs are dropped.
func attachServices(sbs []Sandbox, eps []*v1.ServiceEndpoint, gatewayEndpoint string) {
	idx := make(map[[2]string]int, len(sbs))
	for i, sb := range sbs {
		idx[[2]string{sb.Workspace, sb.Name}] = i
	}
	for _, ep := range eps {
		i, ok := idx[[2]string{ep.Workspace, ep.Sandbox}]
		if !ok {
			continue
		}
		svc := Service{Name: ep.Name}
		if ep.URL != "" {
			svc.URL = serviceURL(ep.URL, gatewayEndpoint)
		}
		sbs[i].Services = append(sbs[i].Services, svc)
	}
	for i := range sbs {
		slices.SortFunc(sbs[i].Services, func(a, b Service) int {
			return cmp.Compare(a.Name, b.Name) // unique within a sandbox
		})
	}
}

// serviceURL puts the gateway's external port into the service URL the
// gateway sends, which carries the gateway's own listen port; like the
// CLI's service_url_for_gateway, it drops the port if it is the default
// of the service URL's scheme. It returns raw if either URL does not
// parse.
func serviceURL(raw, gatewayEndpoint string) string {
	svc, err := url.Parse(raw)
	if err != nil || svc.Host == "" {
		return raw
	}
	gw, err := url.Parse(gatewayEndpoint)
	if err != nil {
		return raw
	}
	port := cmp.Or(gw.Port(), defaultPort(gw.Scheme))
	// The gateway names service hosts, so they are never IPv6 literals.
	svc.Host = svc.Hostname()
	if port != "" && port != defaultPort(svc.Scheme) {
		svc.Host = net.JoinHostPort(svc.Host, port)
	}
	return svc.String()
}

// defaultPort is the default port of an http or https URL, else empty.
func defaultPort(scheme string) string {
	switch scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}
