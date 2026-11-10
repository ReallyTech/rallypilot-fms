package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestReportRolesAndBackup(t *testing.T) {
	harness := newHarness(t)
	client := harness.login(t, "referee")
	for _, name := range []string{"wpa-keys.csv", "cycle-qualification.csv"} {
		response, err := client.Get(harness.url + "/api/v1/reports/" + name)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: %d", name, response.StatusCode)
		}
	}
	response, err := client.Get(harness.url + "/api/v1/reports/unknown")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatal(response.StatusCode)
	}
	client = harness.login(t, "root")
	response, err = client.Get(harness.url + "/api/v1/backup")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 || !strings.HasPrefix(string(content), "SQLite format 3\x00") {
		t.Fatalf("backup status %d", response.StatusCode)
	}
}
