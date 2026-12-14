package cloudconnexa

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
)

func TestAccCloudConnexaHostConnector_status(t *testing.T) {
	testAccConnectorStatus(t, "cloudconnexa_host_connector", testAccHostConnectorStatusConfig,
		func(c *cloudconnexa.Client, id string) (bool, error) {
			connector, err := c.HostConnectors.GetByID(id)
			if err != nil {
				return false, err
			}
			return connector.Licensed, nil
		},
		func(c *cloudconnexa.Client, id string) error { return c.HostConnectors.Suspend(id) },
	)
}

func TestAccCloudConnexaNetworkConnector_status(t *testing.T) {
	testAccConnectorStatus(t, "cloudconnexa_network_connector", testAccNetworkConnectorStatusConfig,
		func(c *cloudconnexa.Client, id string) (bool, error) {
			connector, err := c.NetworkConnectors.GetByID(id)
			if err != nil {
				return false, err
			}
			return connector.Licensed, nil
		},
		func(c *cloudconnexa.Client, id string) error { return c.NetworkConnectors.Suspend(id) },
	)
}

func testAccConnectorStatus(
	t *testing.T,
	resourceType string,
	config func(rName, status string) string,
	licensed func(c *cloudconnexa.Client, id string) (bool, error),
	suspend func(c *cloudconnexa.Client, id string) error,
) {
	rName := acctest.RandomWithPrefix("tf-acc-status")
	resourceName := resourceType + ".test"
	var id string
	recordID := func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		id = rs.Primary.ID
		return nil
	}

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			if _, err := licensed(testAccProvider.Meta().(*cloudconnexa.Client), id); err == nil {
				return fmt.Errorf("connector %s still exists", id)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(rName, "SUSPENDED"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "status", "SUSPENDED"),
					testAccCheckConnectorLicensed(resourceName, licensed, false),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "profile"},
			},
			{
				Config: config(rName, "ACTIVE"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "status", "ACTIVE"),
					testAccCheckConnectorLicensed(resourceName, licensed, true),
					recordID,
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "profile"},
			},
			{
				PreConfig: func() {
					if err := suspend(testAccProvider.Meta().(*cloudconnexa.Client), id); err != nil {
						t.Fatal(err)
					}
				},
				Config:             config(rName, "ACTIVE"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config(rName, "ACTIVE"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "status", "ACTIVE"),
					testAccCheckConnectorLicensed(resourceName, licensed, true),
				),
			},
		},
	})
}

func testAccCheckConnectorLicensed(
	resourceName string,
	licensed func(c *cloudconnexa.Client, id string) (bool, error),
	want bool,
) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		got, err := licensed(testAccProvider.Meta().(*cloudconnexa.Client), rs.Primary.ID)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("connector %s: licensed = %t, want %t", rs.Primary.ID, got, want)
		}
		return nil
	}
}

func testAccHostConnectorStatusConfig(rName, status string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = "%[1]s"
}

resource "cloudconnexa_host" "test" {
  name = "%[2]s"
}

resource "cloudconnexa_host_connector" "test" {
  name          = "%[2]s"
  vpn_region_id = "us-east-1"
  host_id       = cloudconnexa_host.test.id
  status        = "%[3]s"
}
`, testBaseURL, rName, status)
}

func testAccNetworkConnectorStatusConfig(rName, status string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = "%[1]s"
}

resource "cloudconnexa_network" "test" {
  name            = "%[2]s"
  egress          = false
  internet_access = "SPLIT_TUNNEL_ON"
}

resource "cloudconnexa_network_connector" "test" {
  name          = "%[2]s"
  vpn_region_id = "us-east-1"
  network_id    = cloudconnexa_network.test.id
  status        = "%[3]s"
}
`, testBaseURL, rName, status)
}
