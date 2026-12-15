package cloudconnexa

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccCloudConnexaNetworkApplication_moveNetwork(t *testing.T) {
	rn := "cloudconnexa_network_application.test"
	suffix := acctest.RandStringFromCharSet(10, alphabet)
	var firstID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckCloudConnexaNetworkApplicationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudConnexaNetworkApplicationMoveConfig(suffix, "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(rn, "network_id", "cloudconnexa_network.a", "id"),
					testAccCaptureID(rn, &firstID),
					testAccCheckNetworkApplicationOnNetwork(rn, "cloudconnexa_network.a"),
				),
			},
			{
				Config: testAccCloudConnexaNetworkApplicationMoveConfig(suffix, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(rn, "network_id", "cloudconnexa_network.b", "id"),
					testAccCheckIDUnchanged(rn, &firstID),
					testAccCheckNetworkApplicationOnNetwork(rn, "cloudconnexa_network.b"),
				),
			},
			{
				ResourceName:      rn,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCloudConnexaNetworkIPService_moveNetwork(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("set %s=1 to run acceptance tests", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	skipIfRoutesAdvancedConfigurationEnabled(t)

	rn := "cloudconnexa_network_ip_service.test"
	suffix := acctest.RandStringFromCharSet(10, alphabet)
	var firstID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckCloudConnexaNetworkIPServiceDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudConnexaNetworkIPServiceMoveConfig(suffix, "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(rn, "network_id", "cloudconnexa_network.a", "id"),
					testAccCaptureID(rn, &firstID),
					testAccCheckNetworkIPServiceOnNetwork(rn, "cloudconnexa_network.a"),
				),
			},
			{
				Config: testAccCloudConnexaNetworkIPServiceMoveConfig(suffix, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(rn, "network_id", "cloudconnexa_network.b", "id"),
					testAccCheckIDUnchanged(rn, &firstID),
					testAccCheckNetworkIPServiceOnNetwork(rn, "cloudconnexa_network.b"),
				),
			},
			{
				ResourceName:      rn,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func skipIfRoutesAdvancedConfigurationEnabled(t *testing.T) {
	t.Helper()
	c, err := cloudconnexa.NewClient(testBaseURL, os.Getenv(ClientIDEnvVar), os.Getenv(ClientSecretEnvVar))
	if err != nil {
		t.Fatalf("failed to create CloudConnexa client: %s", err)
	}
	enabled, err := c.Settings.GetRoutesAdvancedConfigurationEnabled()
	if err != nil {
		t.Fatalf("failed to read routes advanced configuration setting: %s", err)
	}
	if enabled {
		t.Skip("the API does not move IP services while Routes Advanced Configuration is enabled")
	}
}

func testAccCaptureID(rn string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[rn]
		if !ok {
			return fmt.Errorf("not found: %s", rn)
		}
		*id = rs.Primary.ID
		return nil
	}
}

func testAccCheckIDUnchanged(rn string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[rn]
		if !ok {
			return fmt.Errorf("not found: %s", rn)
		}
		if rs.Primary.ID != *id {
			return fmt.Errorf("%s was replaced: ID %s, want %s", rn, rs.Primary.ID, *id)
		}
		return nil
	}
}

func testAccNetworkIDs(s *terraform.State, rn, networkRn string) (string, string, error) {
	rs, ok := s.RootModule().Resources[rn]
	if !ok {
		return "", "", fmt.Errorf("not found: %s", rn)
	}
	network, ok := s.RootModule().Resources[networkRn]
	if !ok {
		return "", "", fmt.Errorf("not found: %s", networkRn)
	}
	return rs.Primary.ID, network.Primary.ID, nil
}

func testAccCheckNetworkApplicationOnNetwork(rn, networkRn string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, networkID, err := testAccNetworkIDs(s, rn, networkRn)
		if err != nil {
			return err
		}
		c := testAccProvider.Meta().(*cloudconnexa.Client)
		application, err := c.NetworkApplications.Get(id)
		if err != nil {
			return err
		}
		if application == nil {
			return fmt.Errorf("network application %s not found", id)
		}
		if application.NetworkItemID != networkID {
			return fmt.Errorf("network application %s is on network %s, want %s", id, application.NetworkItemID, networkID)
		}
		return nil
	}
}

func testAccCheckNetworkIPServiceOnNetwork(rn, networkRn string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, networkID, err := testAccNetworkIDs(s, rn, networkRn)
		if err != nil {
			return err
		}
		c := testAccProvider.Meta().(*cloudconnexa.Client)
		service, err := c.NetworkIPServices.Get(id)
		if err != nil {
			return err
		}
		if service == nil {
			return fmt.Errorf("network IP service %s not found", id)
		}
		if service.NetworkItemID != networkID {
			return fmt.Errorf("network IP service %s is on network %s, want %s", id, service.NetworkItemID, networkID)
		}
		return nil
	}
}

func testAccCheckCloudConnexaNetworkApplicationDestroy(s *terraform.State) error {
	c := testAccProvider.Meta().(*cloudconnexa.Client)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cloudconnexa_network_application" {
			continue
		}
		application, err := c.NetworkApplications.Get(rs.Primary.ID)
		if err == nil && application != nil {
			return fmt.Errorf("network application %s still exists", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckCloudConnexaNetworkIPServiceDestroy(s *terraform.State) error {
	c := testAccProvider.Meta().(*cloudconnexa.Client)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cloudconnexa_network_ip_service" {
			continue
		}
		service, err := c.NetworkIPServices.Get(rs.Primary.ID)
		if err == nil && service != nil {
			return fmt.Errorf("network IP service %s still exists", rs.Primary.ID)
		}
	}
	return nil
}

func testAccNetworkMoveNetworksConfig(suffix string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = "%[1]s"
}

resource "cloudconnexa_network" "a" {
  name = "tf-acc-a-%[2]s"
}

resource "cloudconnexa_network" "b" {
  name = "tf-acc-b-%[2]s"
}
`, testBaseURL, suffix)
}

func testAccCloudConnexaNetworkApplicationMoveConfig(suffix, network string) string {
	return testAccNetworkMoveNetworksConfig(suffix) + fmt.Sprintf(`
resource "cloudconnexa_network_application" "test" {
  name       = "tf-acc-%[1]s"
  network_id = cloudconnexa_network.%[2]s.id

  routes {
    domain            = "tf-acc-%[1]s.example.com"
    allow_embedded_ip = false
  }

  config {
    service_types = ["ANY"]
  }
}
`, suffix, network)
}

func testAccCloudConnexaNetworkIPServiceMoveConfig(suffix, network string) string {
	return testAccNetworkMoveNetworksConfig(suffix) + fmt.Sprintf(`
resource "cloudconnexa_network_ip_service" "test" {
  name       = "tf-acc-%[1]s"
  type       = "SERVICE_DESTINATION"
  network_id = cloudconnexa_network.%[2]s.id
  routes     = ["10.213.77.0/24"]

  config {
    service_types = ["ANY"]
  }
}
`, suffix, network)
}

type networkMoveCase struct {
	resource    *schema.Resource
	path        string
	state       map[string]string
	config      map[string]interface{}
	getResponse string
}

func networkApplicationMoveCase() networkMoveCase {
	return networkMoveCase{
		resource: resourceNetworkApplication(),
		path:     "/api/v1/networks/applications/item-id",
		state: map[string]string{
			"id":                         "item-id",
			"name":                       "app",
			"description":                "d",
			"network_id":                 "net-a",
			"routes.#":                   "1",
			"routes.0.domain":            "app.example.com",
			"routes.0.allow_embedded_ip": "false",
			"routes.0.exact_match":       "false",
			"config.#":                   "1",
			"config.0.service_types.#":   "1",
			"config.0.service_types.0":   "ANY",
		},
		config: map[string]interface{}{
			"name":        "app",
			"description": "d",
			"network_id":  "net-b",
			"routes":      []interface{}{map[string]interface{}{"domain": "app.example.com"}},
			"config":      []interface{}{map[string]interface{}{"service_types": []interface{}{"ANY"}}},
		},
		getResponse: `{"id":"item-id","name":"app","description":"d","networkItemType":"NETWORK","networkItemId":"%s","routes":[{"domain":"app.example.com"}],"config":{"serviceTypes":["ANY"]}}`,
	}
}

func networkIPServiceMoveCase() networkMoveCase {
	return networkMoveCase{
		resource: resourceNetworkIPService(),
		path:     "/api/v1/networks/ip-services/item-id",
		state: map[string]string{
			"id":                       "item-id",
			"name":                     "svc",
			"description":              "d",
			"type":                     "SERVICE_DESTINATION",
			"network_id":               "net-a",
			"routes.#":                 "1",
			"routes.0":                 "10.10.0.0/24",
			"config.#":                 "1",
			"config.0.service_types.#": "1",
			"config.0.service_types.0": "ANY",
		},
		config: map[string]interface{}{
			"name":        "svc",
			"description": "d",
			"type":        "SERVICE_DESTINATION",
			"network_id":  "net-b",
			"routes":      []interface{}{"10.10.0.0/24"},
			"config":      []interface{}{map[string]interface{}{"service_types": []interface{}{"ANY"}}},
		},
		getResponse: `{"id":"item-id","name":"svc","description":"d","type":"SERVICE_DESTINATION","networkItemType":"NETWORK","networkItemId":"%s","routes":[{"subnet":"10.10.0.0/24"}],"config":{"serviceTypes":["ANY"]}}`,
	}
}

func applyNetworkMove(t *testing.T, tc networkMoveCase, handler http.Handler) (*terraform.InstanceState, bool) {
	t.Helper()
	c := newHostUnitTestClient(t, handler)
	ctx := context.Background()
	state := &terraform.InstanceState{ID: "item-id", Attributes: tc.state}

	diff, err := tc.resource.SimpleDiff(ctx, state, terraform.NewResourceConfigRaw(tc.config), c)
	require.NoError(t, err)
	require.NotNil(t, diff)
	require.False(t, diff.RequiresNew(), "changing network_id must not replace the resource")
	require.Contains(t, diff.Attributes, "network_id")

	newState, diags := tc.resource.Apply(ctx, state, diff, c)
	return newState, diags.HasError()
}

func networkMoveHandler(t *testing.T, tc networkMoveCase, putStatus int, putNetwork string, current *string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tc.path {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			var sent map[string]interface{}
			require.NoError(t, json.Unmarshal(body, &sent))
			assert.Equal(t, "net-b", sent["networkItemId"])
			if putStatus != http.StatusOK {
				w.WriteHeader(putStatus)
				_, _ = w.Write([]byte(`{"errorMessage":"move rejected"}`))
				return
			}
			*current = putNetwork
			_, _ = fmt.Fprintf(w, tc.getResponse, putNetwork)
		case http.MethodGet:
			_, _ = fmt.Fprintf(w, tc.getResponse, *current)
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}

func networkMoveCases() map[string]func() networkMoveCase {
	return map[string]func() networkMoveCase{
		"application": networkApplicationMoveCase,
		"ip_service":  networkIPServiceMoveCase,
	}
}

func TestUnitNetworkItemMove_InPlace(t *testing.T) {
	for name, newCase := range networkMoveCases() {
		t.Run(name, func(t *testing.T) {
			tc := newCase()
			current := "net-a"
			newState, failed := applyNetworkMove(t, tc, networkMoveHandler(t, tc, http.StatusOK, "net-b", &current))
			require.False(t, failed)
			assert.Equal(t, "item-id", newState.ID)
			assert.Equal(t, "net-b", newState.Attributes["network_id"])
		})
	}
}

func TestUnitNetworkItemMove_RejectedKeepsOldNetwork(t *testing.T) {
	for name, newCase := range networkMoveCases() {
		t.Run(name, func(t *testing.T) {
			tc := newCase()
			current := "net-a"
			newState, failed := applyNetworkMove(t, tc, networkMoveHandler(t, tc, http.StatusBadRequest, "", &current))
			require.True(t, failed)
			assert.Equal(t, "item-id", newState.ID)
			assert.Equal(t, "net-a", newState.Attributes["network_id"])
		})
	}
}

func TestUnitNetworkItemMove_IgnoredByAPIKeepsOldNetwork(t *testing.T) {
	for name, newCase := range networkMoveCases() {
		t.Run(name, func(t *testing.T) {
			tc := newCase()
			current := "net-a"
			newState, failed := applyNetworkMove(t, tc, networkMoveHandler(t, tc, http.StatusOK, "net-a", &current))
			require.True(t, failed)
			assert.Equal(t, "net-a", newState.Attributes["network_id"])
		})
	}
}
