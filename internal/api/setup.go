package api

import "net/http"

// routeSetup registers event setup beyond the basics in match.go.
func (s *Server) routeSetup(_ *http.ServeMux) {}
