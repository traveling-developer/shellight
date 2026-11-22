package gateway

import (
	"reflect"
	"testing"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

func TestServiceURL(t *testing.T) {
	// The first three come from the CLI's tests of service_url_for_gateway.
	for _, tc := range []struct{ raw, gateway, want string }{
		{"https://quiet-flamingo--notebook.navigator.openshell.localhost:8080/", "https://127.0.0.1:31886",
			"https://quiet-flamingo--notebook.navigator.openshell.localhost:31886/"},
		{"https://quiet-flamingo--notebook.navigator.openshell.localhost:8080/", "https://gateway.example.com",
			"https://quiet-flamingo--notebook.navigator.openshell.localhost/"},
		{"http://quiet-flamingo--notebook.navigator.openshell.localhost:8080/", "https://127.0.0.1:31886",
			"http://quiet-flamingo--notebook.navigator.openshell.localhost:31886/"},
		{"https://default--web.openshell.localhost:17690/", "https://127.0.0.1:17690",
			"https://default--web.openshell.localhost:17690/"},
		// The gateway's default port is not the default of the service's
		// scheme.
		{"http://default--web.openshell.localhost:8080/", "https://gateway.example.com",
			"http://default--web.openshell.localhost:443/"},
		{"not a url", "https://127.0.0.1:17690", "not a url"},
		{"https://default--web.openshell.localhost:8080/", "%", "https://default--web.openshell.localhost:8080/"},
	} {
		if got := serviceURL(tc.raw, tc.gateway); got != tc.want {
			t.Errorf("serviceURL(%q, %q) = %q, want %q", tc.raw, tc.gateway, got, tc.want)
		}
	}
}

func TestAttachServices(t *testing.T) {
	sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "a", Workspace: "team"}, {Name: "b", Workspace: "default"}}
	attachServices(sbs, []*v1.ServiceEndpoint{
		{Workspace: "default", Sandbox: "a", Name: "web", URL: "https://default--a--web.openshell.localhost:8080/"},
		{Workspace: "default", Sandbox: "a", Name: "", URL: "https://default--a.openshell.localhost:8080/"},
		{Workspace: "team", Sandbox: "a", Name: "api"},
		{Workspace: "default", Sandbox: "gone", Name: "web", URL: "https://default--gone--web.openshell.localhost:8080/"},
	}, "https://127.0.0.1:17690")
	want := []Sandbox{
		{Name: "a", Workspace: "default", Services: []Service{
			{Name: "", URL: "https://default--a.openshell.localhost:17690/"},
			{Name: "web", URL: "https://default--a--web.openshell.localhost:17690/"},
		}},
		{Name: "a", Workspace: "team", Services: []Service{{Name: "api"}}},
		{Name: "b", Workspace: "default"},
	}
	if !reflect.DeepEqual(sbs, want) {
		t.Errorf("sandboxes =\n%+v\nwant\n%+v", sbs, want)
	}
}
