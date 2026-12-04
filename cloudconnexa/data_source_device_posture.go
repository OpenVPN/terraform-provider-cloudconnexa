package cloudconnexa

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
)

func dataSourceDevicePosture() *schema.Resource {
	return &schema.Resource{
		Description: "Use a `cloudconnexa_device_posture` data source to read a Device Posture policy by ID or name.",
		ReadContext: dataSourceDevicePostureRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "name"},
				Description:  "The Device Posture policy ID.",
			},
			"name": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "name"},
				Description:  "The Device Posture policy name.",
			},
			"description": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The Device Posture policy description.",
			},
			"user_groups_ids": {
				Type:        schema.TypeSet,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "IDs of the User Groups the policy applies to.",
			},
			"windows": dataSourceDevicePostureOSBlockSchema("Windows", devicePostureWindowsResource()),
			"macos":   dataSourceDevicePostureOSBlockSchema("macOS", devicePostureMacOSResource()),
			"linux":   dataSourceDevicePostureOSBlockSchema("Linux", devicePostureLinuxResource()),
			"android": dataSourceDevicePostureOSBlockSchema("Android", devicePostureMobileResource()),
			"ios":     dataSourceDevicePostureOSBlockSchema("iOS", devicePostureMobileResource()),
		},
	}
}

func dataSourceDevicePostureOSBlockSchema(osName string, elem *schema.Resource) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Computed:    true,
		Elem:        elem,
		Description: osName + " settings.",
	}
}

func dataSourceDevicePostureRead(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(*cloudconnexa.Client)
	var (
		dp  *cloudconnexa.DevicePosture
		err error
	)
	if id, ok := d.GetOk("id"); ok {
		dp, err = c.DevicePostures.Get(id.(string))
	} else {
		dp, err = c.DevicePostures.GetByName(d.Get("name").(string))
	}
	if err != nil {
		return diag.Errorf("Failed to get device posture: %s", err)
	}
	return setDevicePostureData(d, dp, func(string) bool { return true })
}
