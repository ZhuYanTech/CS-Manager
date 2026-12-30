package chatgpt

import (
	"os"
	"testing"
)

func TestInstalledCatalog(t *testing.T) {
	if os.Getenv("CS_TEST_CHATGPT_CATALOG") != "1" {
		t.Skip("requires a local ChatGPT login")
	}
	c, err := Discover(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Models) == 0 || c.Plan == "" {
		t.Fatal("missing models or plan")
	}
	t.Logf("%d models, %d rate windows", len(c.Models), len(c.Limits))
	for _, m := range c.Models {
		if m.Default {
			t.Logf("default %s, efforts %v (%s)", m.ID, m.Efforts, m.DefaultEffort)
		}
	}
}
