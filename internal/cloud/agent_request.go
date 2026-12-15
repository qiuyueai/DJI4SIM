package cloud

import (
	"net/http"
	"net/url"
	"strings"
)

func (a *Agent) signAgentHTTPRequest(request *http.Request, body []byte) error {
	key, err := a.ensureAgentKey()
	if err != nil {
		return err
	}
	return signAgentRequest(request, key, body, a.endpointPath(request.URL.Path))
}

// endpointPath removes the server_url path prefix before signing. Reverse
// proxies normally mount the cloud service under a prefix and forward the
// stripped /api/... path to the Go server.
func (a *Agent) endpointPath(path string) string {
	parsed, err := url.Parse(a.cfg.ServerURL)
	if err != nil {
		return path
	}
	prefix := strings.TrimRight(parsed.Path, "/")
	if prefix != "" && strings.HasPrefix(path, prefix+"/") {
		return strings.TrimPrefix(path, prefix)
	}
	return path
}
