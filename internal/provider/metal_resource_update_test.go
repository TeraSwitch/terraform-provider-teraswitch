package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"
)

// fakeMetalAPI answers the calls the metal resource makes for one server and
// records the writes it receives.
type fakeMetalAPI struct {
	mu       sync.Mutex
	service  map[string]any
	commands []string
	created  int
	// noAddresses makes every response leave the addresses out, as the API does
	// while a server is still being provisioned.
	noAddresses bool
}

func withoutAddresses(result map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range result {
		if k != "ipAddresses" {
			out[k] = v
		}
	}
	return out
}

func (f *fakeMetalAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	result, _ := f.service["result"].(map[string]any)
	body, _ := io.ReadAll(r.Body)

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v2/Metal":
		f.created++
		// A new server has no addresses yet; they show up on a later read.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": withoutAddresses(result)})
		return
	case r.Method == http.MethodPost && r.URL.Path == "/v2/Metal/101/PowerCommand":
		var req struct {
			Command string `json:"command"`
		}
		// The real API rejects a power command that is not a JSON body.
		if r.URL.RawQuery != "" || json.Unmarshal(body, &req) != nil || req.Command == "" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		f.commands = append(f.commands, req.Command)
		result["powerState"] = "On"
		if req.Command == "PowerOff" {
			result["powerState"] = "Off"
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v2/Metal/101/rename":
		var req struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(body, &req) != nil || req.Name == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result["displayName"] = req.Name
	}

	w.Header().Set("Content-Type", "application/json")
	if f.noAddresses {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": withoutAddresses(result)})
		return
	}
	_ = json.NewEncoder(w).Encode(f.service)
}

func (f *fakeMetalAPI) receivedCommands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

func (f *fakeMetalAPI) createCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.created
}

// startFakeMetalAPI serves testdata/metal-service.json and points the provider
// at it with a key that works nowhere else.
func startFakeMetalAPI(t *testing.T) *fakeMetalAPI {
	t.Helper()

	raw, err := os.ReadFile("testdata/metal-service.json")
	require.NoError(t, err)

	api := &fakeMetalAPI{}
	require.NoError(t, json.Unmarshal(raw, &api.service))

	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)

	t.Setenv("TERASWITCH_DEV_API_URL", srv.URL)
	t.Setenv("TERASWITCH_API_KEY", "not-a-real-key")
	t.Setenv("TERASWITCH_PROJECT_ID", "1")

	return api
}

// fakeMetalConfig matches the server in testdata/metal-service.json except for
// the two values under test. image_id is written the way the API reports it for
// a deployed server ("ubuntu:jammy"), not the way it is ordered ("ubuntu-jammy"):
// Read overwrites image_id with the reported form, and a difference there plans
// a replacement that would hide what these tests check.
func fakeMetalConfig(displayName, power string) string {
	return fmt.Sprintf(`
resource "teraswitch_metal" "test" {
  region_id           = "LAX1"
  display_name        = %q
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
`, displayName, power)
}

// editConfig replaces one piece of a config and fails the test when the text
// is not there, so a formatting change cannot turn an edit into a no-op.
func editConfig(t *testing.T, config, old, replacement string) string {
	t.Helper()
	require.Equal(t, 1, strings.Count(config, old), "config text %q not found exactly once", old)
	return strings.Replace(config, old, replacement, 1)
}

// withoutProjectID drops project_id from the server block.
func withoutProjectID(t *testing.T, config string) string {
	t.Helper()
	return editConfig(t, config, "  project_id          = 1\n", "")
}

func importFakeMetal() resource.TestStep {
	return resource.TestStep{
		Config:             fakeMetalConfig("web-01", "On"),
		ResourceName:       "teraswitch_metal.test",
		ImportState:        true,
		ImportStateId:      "101",
		ImportStatePersist: true,
	}
}

// Changing desired_power_state on an existing server must send the matching
// power command and finish the apply without an error.
func TestMetalResource_PowerStateChangeAppliesCleanly(t *testing.T) {
	api := startFakeMetalAPI(t)

	wantCommands := func(want ...string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := api.receivedCommands(); fmt.Sprint(got) != fmt.Sprint(want) {
				return fmt.Errorf("power commands = %v, want %v", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			importFakeMetal(),
			{
				Config: fakeMetalConfig("web-01", "Off"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "desired_power_state", "Off"),
					resource.TestCheckResourceAttr("teraswitch_metal.test", "ip_addresses.#", "2"),
					wantCommands("PowerOff"),
				),
			},
			{
				Config: fakeMetalConfig("web-01", "On"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "desired_power_state", "On"),
					wantCommands("PowerOff", "PowerOn"),
				),
			},
		},
	})
}

// usesFirstAddress is a second resource built from the server's addresses.
const usesFirstAddress = `
resource "terraform_data" "uses_address" {
  input = teraswitch_metal.test.ip_addresses[0]
}
`

// A rename is an in-place update too and must also finish without an error.
// The addresses stay known in the plan, so a resource built from one of them
// must not show a change.
func TestMetalResource_RenameAppliesCleanly(t *testing.T) {
	startFakeMetalAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			importFakeMetal(),
			{
				Config: fakeMetalConfig("web-01", "On") + usesFirstAddress,
			},
			{
				Config: fakeMetalConfig("web-02", "On") + usesFirstAddress,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("teraswitch_metal.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("terraform_data.uses_address", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "display_name", "web-02"),
					resource.TestCheckResourceAttr("teraswitch_metal.test", "ip_addresses.#", "2"),
				),
			},
		},
	})
}

// Creating a server without wait_for_ready (the default) must finish without
// an error. An errored create leaves the resource tainted, and the next apply
// would then destroy the new server and order another.
func TestMetalResource_CreateWithoutWaitAppliesCleanly(t *testing.T) {
	api := startFakeMetalAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fakeMetalConfig("web-01", "On"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "id", "101"),
					resource.TestCheckResourceAttr("teraswitch_metal.test", "wait_for_ready", "false"),
					resource.TestCheckNoResourceAttr("teraswitch_metal.test", "ip_addresses.#"),
				),
			},
			{
				// A second apply of the same configuration must not order again,
				// and its refresh fills in the addresses the server now has.
				Config: fakeMetalConfig("web-01", "On"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "ip_addresses.#", "2"),
					func(*terraform.State) error {
						if got := api.createCount(); got != 1 {
							return fmt.Errorf("create requests = %d, want 1", got)
						}
						return nil
					},
				),
			},
		},
	})
}

// usesProject is a second resource built from the server's project.
const usesProject = `
resource "terraform_data" "uses_project" {
  input = teraswitch_metal.test.project_id
}
`

// The project may be left out of the server block. The API creates the server
// in the API key's project (1 in the fake) whatever the provider sends, so the
// create must finish without an error and record that project, even when the
// provider-wide setting names a different one. A resource built from
// project_id must then show no change.
func TestMetalResource_CreateWithProviderProjectAppliesCleanly(t *testing.T) {
	api := startFakeMetalAPI(t)
	t.Setenv("TERASWITCH_PROJECT_ID", "2")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: withoutProjectID(t, fakeMetalConfig("web-01", "On")) + usesProject,
				Check:  resource.TestCheckResourceAttr("teraswitch_metal.test", "project_id", "1"),
			},
			{
				Config: withoutProjectID(t, fakeMetalConfig("web-01", "On")) + usesProject,
				Check: func(*terraform.State) error {
					if got := api.createCount(); got != 1 {
						return fmt.Errorf("create requests = %d, want 1", got)
					}
					return nil
				},
			},
		},
	})
}

// An imported server whose block leaves project_id out must plan no change,
// and adding the server's own project to the block later must not replace it.
// A block value that differs from the server's project still plans a
// replacement, as before.
func TestMetalResource_ImportWithProviderProjectPlansNoChange(t *testing.T) {
	startFakeMetalAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			importFakeMetal(),
			{
				Config: withoutProjectID(t, fakeMetalConfig("web-01", "On")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: fakeMetalConfig("web-01", "On"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Nothing moves: the API would create the replacement in the API
				// key's project again. This only pins the existing plan behaviour.
				Config:             editConfig(t, fakeMetalConfig("web-01", "On"), "project_id          = 1", "project_id          = 2"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("teraswitch_metal.test", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
		},
	})
}

// Renaming a server whose block leaves project_id out must finish without an
// error: project_id keeps its stored value in the plan.
func TestMetalResource_RenameWithProviderProjectAppliesCleanly(t *testing.T) {
	startFakeMetalAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			importFakeMetal(),
			{
				Config: withoutProjectID(t, fakeMetalConfig("web-01", "On")),
			},
			{
				Config: withoutProjectID(t, fakeMetalConfig("web-02", "On")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "display_name", "web-02"),
					resource.TestCheckResourceAttr("teraswitch_metal.test", "project_id", "1"),
				),
			},
		},
	})
}

// A server created without the wait has no addresses while it is provisioning.
// Renaming it in that window must finish without an error: the stored null
// address list is kept in the plan.
func TestMetalResource_RenameBeforeAddressesExistAppliesCleanly(t *testing.T) {
	api := startFakeMetalAPI(t)
	api.noAddresses = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fakeMetalConfig("web-01", "On"),
				Check:  resource.TestCheckNoResourceAttr("teraswitch_metal.test", "ip_addresses.#"),
			},
			{
				Config: fakeMetalConfig("web-02", "On"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "display_name", "web-02"),
					resource.TestCheckNoResourceAttr("teraswitch_metal.test", "ip_addresses.#"),
				),
			},
		},
	})
}

// With wait_for_ready the addresses come from the wait, not the create
// response, and a resource built from one of them gets it in the same apply.
// The wait polls every 3 seconds, so this test takes a few seconds.
func TestMetalResource_CreateWithWaitGivesAddressesInSameApply(t *testing.T) {
	startFakeMetalAPI(t)

	config := editConfig(t, fakeMetalConfig("web-01", "On"),
		"  lifecycle {", "  wait_for_ready = true\n  lifecycle {") + usesFirstAddress

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("teraswitch_metal.test", "ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("terraform_data.uses_address", "output", "10.0.0.5"),
				),
			},
		},
	})
}
