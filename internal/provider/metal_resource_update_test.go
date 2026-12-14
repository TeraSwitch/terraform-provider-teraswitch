package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"
)

// fakeMetalAPI answers the calls the metal resource makes for one existing
// server and records every power command it receives.
type fakeMetalAPI struct {
	mu       sync.Mutex
	service  map[string]any
	commands []string
}

var powerCommandPath = regexp.MustCompile(`^/v2/Metal/101/PowerCommand$`)

func (f *fakeMetalAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.Method == http.MethodPost && powerCommandPath.MatchString(r.URL.Path) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Command string `json:"command"`
		}
		// The real API rejects a power command that is not a JSON body.
		if r.URL.RawQuery != "" || json.Unmarshal(body, &req) != nil || req.Command == "" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		f.commands = append(f.commands, req.Command)
		state := "On"
		if req.Command == "PowerOff" {
			state = "Off"
		}
		if result, ok := f.service["result"].(map[string]any); ok {
			result["powerState"] = state
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(f.service)
}

func (f *fakeMetalAPI) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

// Changing desired_power_state on an existing server must send the matching
// power command and finish the apply without an error.
func TestMetalResource_PowerStateChangeAppliesCleanly(t *testing.T) {
	raw, err := os.ReadFile("testdata/metal-service.json")
	require.NoError(t, err)

	api := &fakeMetalAPI{}
	require.NoError(t, json.Unmarshal(raw, &api.service))

	srv := httptest.NewServer(api)
	defer srv.Close()

	// Point the provider at the fake API with a key that works nowhere else.
	t.Setenv("TERASWITCH_DEV_API_URL", srv.URL)
	t.Setenv("TERASWITCH_API_KEY", "not-a-real-key")
	t.Setenv("TERASWITCH_PROJECT_ID", "1")

	config := func(power string) string {
		return fmt.Sprintf(`
resource "teraswitch_metal" "test" {
  region_id           = "LAX1"
  display_name        = "web-01"
  tier_id             = "9254"
  project_id          = 1
  image_id            = "ubuntu:jammy"
  memory_gb           = 128
  tags                = ["prod"]
  ssh_key_ids         = [1]
  desired_power_state = %q
  disks = {
    "nvme0n1" = "nvme0n1"
    "nvme1n1" = "nvme1n1"
  }
  lifecycle {
    ignore_changes = [ssh_key_ids]
  }
}
`, power)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config("On"),
				ResourceName:       "teraswitch_metal.test",
				ImportState:        true,
				ImportStateId:      "101",
				ImportStatePersist: true,
			},
			{
				Config: config("Off"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "desired_power_state", "Off"),
					resource.TestCheckResourceAttr("teraswitch_metal.test", "ip_addresses.#", "2"),
					func(*terraform.State) error {
						if got := api.received(); len(got) != 1 || got[0] != "PowerOff" {
							return fmt.Errorf("power commands = %v, want [PowerOff]", got)
						}
						return nil
					},
				),
			},
			{
				Config: config("On"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "desired_power_state", "On"),
					func(*terraform.State) error {
						if got := api.received(); len(got) != 2 || got[1] != "PowerOn" {
							return fmt.Errorf("power commands = %v, want [PowerOff PowerOn]", got)
						}
						return nil
					},
				),
			},
		},
	})
}
