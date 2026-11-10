package simcontrol

import (
	"net/http"
	"testing"
)

func TestListenerRestriction(t *testing.T) {
	if _, err := Start("0.0.0.0:0", false, Handler(func() any { return nil }, nil, nil)); err == nil {
		t.Fatal("public listener accepted")
	}
	server, err := Start("127.0.0.1:0", false, http.NewServeMux())
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
}
