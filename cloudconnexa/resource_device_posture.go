package cloudconnexa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
)

const devicePostureNotFoundErrorCode = "21-11-15"

var (
	devicePostureVersionRegexp = regexp.MustCompile(`^\d+(\.\d+){0,2}$`)
	linuxDistributionRegexp    = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)
	devicePostureOSBlocks      = []string{"windows", "macos", "linux", "android", "ios"}
)

func resourceDevicePosture() *schema.Resource {
	return &schema.Resource{
		Description: "Use `cloudconnexa_device_posture` to manage a Device Posture policy. " +
			"Each OS block configures whether devices running that OS may connect and which checks they must pass. " +
			"An omitted OS block is sent to the API as `allowed = false`, so devices running that OS are blocked.",
		CreateContext: resourceDevicePostureCreate,
		ReadContext:   resourceDevicePostureRead,
		UpdateContext: resourceDevicePostureUpdate,
		DeleteContext: resourceDevicePostureDelete,
		CustomizeDiff: validateDevicePostureDiff,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The Device Posture policy name.",
			},
			"description": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The Device Posture policy description.",
			},
			"user_groups_ids": {
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "IDs of the User Groups the policy applies to.",
			},
			"windows": devicePostureOSBlockSchema("Windows", devicePostureWindowsResource()),
			"macos":   devicePostureOSBlockSchema("macOS", devicePostureMacOSResource()),
			"linux":   devicePostureOSBlockSchema("Linux", devicePostureLinuxResource()),
			"android": devicePostureOSBlockSchema("Android", devicePostureMobileResource()),
			"ios":     devicePostureOSBlockSchema("iOS", devicePostureMobileResource()),
		},
	}
}

func devicePostureOSBlockSchema(osName string, elem *schema.Resource) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		MaxItems:    1,
		Elem:        elem,
		Description: fmt.Sprintf("%s settings. When omitted, devices running %s are not allowed.", osName, osName),
	}
}

func devicePostureAllowedSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeBool,
		Required:    true,
		Description: "Whether devices running this OS may connect. The other checks of the block apply only when `true`.",
	}
}

func devicePostureVersionSchema(description string, maxLength int) *schema.Schema {
	versionValidator := validation.StringMatch(devicePostureVersionRegexp, "must be in the form x, x.y or x.y.z")
	versionDescription := "The version, in the form `x`, `x.y` or `x.y.z`."
	if maxLength > 0 {
		versionValidator = validation.All(versionValidator, validation.StringLenBetween(1, maxLength))
		versionDescription = fmt.Sprintf("The version, in the form `x`, `x.y` or `x.y.z`, up to %d characters.", maxLength)
	}
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		MaxItems:    1,
		Description: description,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"version": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: versionValidator,
					Description:  versionDescription,
				},
				"condition": {
					Type:     schema.TypeString,
					Required: true,
					ValidateFunc: validation.StringInSlice([]string{
						cloudconnexa.VersionConditionGTE,
						cloudconnexa.VersionConditionLTE,
						cloudconnexa.VersionConditionEqual,
					}, false),
					Description: "How the device version is compared with `version`: `GTE`, `LTE` or `EQUAL`.",
				},
			},
		},
	}
}

func devicePostureOpenVPNConnectVersionSchema() *schema.Schema {
	return devicePostureVersionSchema("Required OpenVPN Connect version.", 11)
}

func devicePostureAntivirusesSchema(allowed []string) *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeSet,
		Optional: true,
		Elem: &schema.Schema{
			Type:         schema.TypeString,
			ValidateFunc: validation.StringInSlice(allowed, false),
		},
		Description: "Antivirus products of which at least one must be running. One of: " + quotedList(allowed) + ".",
	}
}

func devicePostureCertificateSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Optional:    true,
		Description: "PEM-encoded certificate the device must have installed.",
	}
}

func devicePostureWindowsResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"allowed":     devicePostureAllowedSchema(),
			"version":     devicePostureVersionSchema("Required Windows version.", 0),
			"antiviruses": devicePostureAntivirusesSchema(cloudconnexa.WindowsAntiviruses()),
			"custom_antiviruses": {
				Type:     schema.TypeSet,
				Optional: true,
				MaxItems: 5,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validation.StringLenBetween(2, 100),
				},
				Description: "Names of other antivirus products, as reported by Windows Security Center, accepted alongside `antiviruses`. Up to 5 names, each 2-100 characters.",
			},
			"disk_encryption": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    1,
				Description: "Disk encryption requirement.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"type": {
							Type:     schema.TypeString,
							Required: true,
							ValidateFunc: validation.StringInSlice([]string{
								cloudconnexa.DiskEncryptionFullDisk,
								cloudconnexa.DiskEncryptionSpecificVolume,
							}, false),
							Description: "`FULL_DISK` or `SPECIFIC_VOLUME`.",
						},
						"volume": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "The volume that must be encrypted, e.g. `C`. Required when `type` is `SPECIFIC_VOLUME`, not allowed otherwise.",
						},
					},
				},
			},
			"certificate":             devicePostureCertificateSchema(),
			"openvpn_connect_version": devicePostureOpenVPNConnectVersionSchema(),
		},
	}
}

func devicePostureMacOSResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"allowed":     devicePostureAllowedSchema(),
			"version":     devicePostureVersionSchema("Required macOS version.", 0),
			"antiviruses": devicePostureAntivirusesSchema(cloudconnexa.MacOSAntiviruses()),
			"disk_encrypted": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether the disk must be encrypted. Defaults to `false`.",
			},
			"certificate":             devicePostureCertificateSchema(),
			"openvpn_connect_version": devicePostureOpenVPNConnectVersionSchema(),
			"processes": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    1,
				Description: "Processes that must be running on the device.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"paths": {
							Type:     schema.TypeSet,
							Required: true,
							MinItems: 1,
							MaxItems: 5,
							Elem: &schema.Schema{
								Type:         schema.TypeString,
								ValidateFunc: validation.StringLenBetween(3, 260),
							},
							Description: "Whole or partial paths of the processes. From 1 to 5 values, each 3-260 characters.",
						},
						"condition": {
							Type:     schema.TypeString,
							Optional: true,
							Default:  cloudconnexa.ProcessConditionOr,
							ValidateFunc: validation.StringInSlice([]string{
								cloudconnexa.ProcessConditionAnd,
								cloudconnexa.ProcessConditionOr,
							}, false),
							Description: "`AND`: every process must be running. `OR`: at least one of them. Defaults to `OR`.",
						},
					},
				},
			},
		},
	}
}

func devicePostureLinuxResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"allowed":        devicePostureAllowedSchema(),
			"kernel_version": devicePostureVersionSchema("Required Linux kernel version.", 0),
			"distribution": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    10,
				Description: "Allowed Linux distributions. Up to 10, with unique names.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:         schema.TypeString,
							Required:     true,
							ValidateFunc: validation.StringMatch(linuxDistributionRegexp, "must be 1-64 characters of lowercase a-z, 0-9, '.', '_' or '-'"),
							Description: "Distribution ID as in the `ID` field of `/etc/os-release`: `ubuntu`, `debian`, `fedora`, `rhel` " +
								"or a custom ID of lowercase a-z, 0-9, `.`, `_` and `-`, up to 64 characters.",
						},
						"version": devicePostureVersionSchema("Required distribution version (`VERSION_ID` in `/etc/os-release`). Omit to allow any version.", 0),
					},
				},
			},
		},
	}
}

func devicePostureMobileResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"allowed":                 devicePostureAllowedSchema(),
			"version":                 devicePostureVersionSchema("Required OS version.", 0),
			"openvpn_connect_version": devicePostureOpenVPNConnectVersionSchema(),
		},
	}
}

func validateDevicePostureDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	typeKey := "windows.0.disk_encryption.0.type"
	volumeKey := "windows.0.disk_encryption.0.volume"
	if d.NewValueKnown(typeKey) && d.NewValueKnown(volumeKey) {
		encryptionType := d.Get(typeKey).(string)
		volume := d.Get(volumeKey).(string)
		if encryptionType == cloudconnexa.DiskEncryptionSpecificVolume && volume == "" {
			return fmt.Errorf("windows.disk_encryption: volume is required when type is %s", cloudconnexa.DiskEncryptionSpecificVolume)
		}
		if encryptionType == cloudconnexa.DiskEncryptionFullDisk && volume != "" {
			return fmt.Errorf("windows.disk_encryption: volume is not allowed when type is %s", cloudconnexa.DiskEncryptionFullDisk)
		}
	}

	distributions, _ := d.Get("linux.0.distribution").([]interface{})
	seen := make(map[string]bool, len(distributions))
	for i := range distributions {
		nameKey := fmt.Sprintf("linux.0.distribution.%d.name", i)
		if !d.NewValueKnown(nameKey) {
			continue
		}
		name := d.Get(nameKey).(string)
		if seen[name] {
			return fmt.Errorf("linux.distribution: %q is listed more than once", name)
		}
		seen[name] = true
	}
	return nil
}

func resourceDevicePostureCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(*cloudconnexa.Client)
	created, err := c.DevicePostures.Create(expandDevicePosture(d))
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(created.ID)
	return resourceDevicePostureRead(ctx, d, m)
}

func resourceDevicePostureRead(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(*cloudconnexa.Client)
	dp, err := c.DevicePostures.Get(d.Id())
	if err != nil {
		if isDevicePostureNotFoundErr(err) {
			d.SetId("")
			return nil
		}
		return diag.Errorf("Failed to get device posture with ID: %s, %s", d.Id(), err)
	}
	keepConfigured := func(block string) bool {
		return len(d.Get(block).([]interface{})) > 0
	}
	return setDevicePostureData(d, dp, keepConfigured)
}

func resourceDevicePostureUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(*cloudconnexa.Client)
	if _, err := c.DevicePostures.Update(d.Id(), expandDevicePosture(d)); err != nil {
		return diag.FromErr(err)
	}
	return resourceDevicePostureRead(ctx, d, m)
}

func resourceDevicePostureDelete(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(*cloudconnexa.Client)
	if err := c.DevicePostures.Delete(d.Id()); err != nil && !isDevicePostureNotFoundErr(err) {
		return diag.FromErr(err)
	}
	return nil
}

func isDevicePostureNotFoundErr(err error) bool {
	if isNotFoundErr(err) {
		return true
	}
	var apiErr *cloudconnexa.ErrClientResponse
	if !errors.As(err, &apiErr) || apiErr.StatusCode() != http.StatusBadRequest {
		return false
	}
	var body struct {
		ErrorDetails map[string][]struct {
			ErrorCode string `json:"errorCode"`
		} `json:"errorDetails"`
	}
	if json.Unmarshal([]byte(apiErr.Body()), &body) != nil {
		return false
	}
	for _, detail := range body.ErrorDetails["devicePosture"] {
		if detail.ErrorCode == devicePostureNotFoundErrorCode {
			return true
		}
	}
	return false
}

func expandDevicePosture(d *schema.ResourceData) *cloudconnexa.DevicePosture {
	return &cloudconnexa.DevicePosture{
		Name:          d.Get("name").(string),
		Description:   d.Get("description").(string),
		UserGroupsIDs: toStrings(d.Get("user_groups_ids").(*schema.Set).List()),
		Windows:       expandDevicePostureWindows(firstBlock(d.Get("windows"))),
		MacOS:         expandDevicePostureMacOS(firstBlock(d.Get("macos"))),
		Linux:         expandDevicePostureLinux(firstBlock(d.Get("linux"))),
		Android:       expandDevicePostureMobile(firstBlock(d.Get("android"))),
		IOS:           expandDevicePostureMobile(firstBlock(d.Get("ios"))),
	}
}

func firstBlock(v interface{}) map[string]interface{} {
	list, ok := v.([]interface{})
	if !ok || len(list) == 0 || list[0] == nil {
		return nil
	}
	return list[0].(map[string]interface{})
}

func setStrings(v interface{}) []string {
	set, ok := v.(*schema.Set)
	if !ok || set.Len() == 0 {
		return nil
	}
	return toStrings(set.List())
}

func expandDevicePostureVersion(v interface{}) *cloudconnexa.DevicePostureVersion {
	block := firstBlock(v)
	if block == nil {
		return nil
	}
	return &cloudconnexa.DevicePostureVersion{
		Version:   block["version"].(string),
		Condition: block["condition"].(string),
	}
}

func expandDevicePostureWindows(block map[string]interface{}) *cloudconnexa.DevicePostureWindows {
	if block == nil {
		return &cloudconnexa.DevicePostureWindows{}
	}
	windows := &cloudconnexa.DevicePostureWindows{
		Allowed:               block["allowed"].(bool),
		Version:               expandDevicePostureVersion(block["version"]),
		Antiviruses:           setStrings(block["antiviruses"]),
		CustomAntiviruses:     setStrings(block["custom_antiviruses"]),
		Certificate:           block["certificate"].(string),
		OpenVPNConnectVersion: expandDevicePostureVersion(block["openvpn_connect_version"]),
	}
	if encryption := firstBlock(block["disk_encryption"]); encryption != nil {
		windows.DiskEncryption = &cloudconnexa.DiskEncryption{
			Type:   encryption["type"].(string),
			Volume: encryption["volume"].(string),
		}
	}
	return windows
}

func expandDevicePostureMacOS(block map[string]interface{}) *cloudconnexa.DevicePostureMacOS {
	if block == nil {
		return &cloudconnexa.DevicePostureMacOS{}
	}
	macos := &cloudconnexa.DevicePostureMacOS{
		Allowed:               block["allowed"].(bool),
		Version:               expandDevicePostureVersion(block["version"]),
		Antiviruses:           setStrings(block["antiviruses"]),
		DiskEncrypted:         block["disk_encrypted"].(bool),
		Certificate:           block["certificate"].(string),
		OpenVPNConnectVersion: expandDevicePostureVersion(block["openvpn_connect_version"]),
	}
	if processes := firstBlock(block["processes"]); processes != nil {
		macos.Processes = &cloudconnexa.ProcessCheck{
			Paths:     setStrings(processes["paths"]),
			Condition: processes["condition"].(string),
		}
	}
	return macos
}

func expandDevicePostureLinux(block map[string]interface{}) *cloudconnexa.DevicePostureLinux {
	if block == nil {
		return &cloudconnexa.DevicePostureLinux{}
	}
	linux := &cloudconnexa.DevicePostureLinux{
		Allowed:       block["allowed"].(bool),
		KernelVersion: expandDevicePostureVersion(block["kernel_version"]),
	}
	for _, raw := range block["distribution"].([]interface{}) {
		distribution, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		linux.Distributions = append(linux.Distributions, cloudconnexa.LinuxDistribution{
			Name:    distribution["name"].(string),
			Version: expandDevicePostureVersion(distribution["version"]),
		})
	}
	return linux
}

func expandDevicePostureMobile(block map[string]interface{}) *cloudconnexa.DevicePostureMobile {
	if block == nil {
		return &cloudconnexa.DevicePostureMobile{}
	}
	return &cloudconnexa.DevicePostureMobile{
		Allowed:               block["allowed"].(bool),
		Version:               expandDevicePostureVersion(block["version"]),
		OpenVPNConnectVersion: expandDevicePostureVersion(block["openvpn_connect_version"]),
	}
}

func setDevicePostureData(d *schema.ResourceData, dp *cloudconnexa.DevicePosture, keep func(block string) bool) diag.Diagnostics {
	d.SetId(dp.ID)
	blocks := map[string]map[string]interface{}{
		"windows": flattenDevicePostureWindows(dp.Windows),
		"macos":   flattenDevicePostureMacOS(dp.MacOS),
		"linux":   flattenDevicePostureLinux(dp.Linux),
		"android": flattenDevicePostureMobile(dp.Android),
		"ios":     flattenDevicePostureMobile(dp.IOS),
	}
	values := map[string]interface{}{
		"name":            dp.Name,
		"description":     dp.Description,
		"user_groups_ids": dp.UserGroupsIDs,
	}
	for _, name := range devicePostureOSBlocks {
		block := blocks[name]
		if block == nil || (isDisallowedWithoutChecks(block) && !keep(name)) {
			values[name] = []interface{}{}
			continue
		}
		values[name] = []interface{}{block}
	}
	for key, value := range values {
		if err := d.Set(key, value); err != nil {
			return diag.Errorf("failed to set %s: %s", key, err)
		}
	}
	return nil
}

func isDisallowedWithoutChecks(block map[string]interface{}) bool {
	for _, value := range block {
		switch v := value.(type) {
		case bool:
			if v {
				return false
			}
		case string:
			if v != "" {
				return false
			}
		case []interface{}:
			if len(v) > 0 {
				return false
			}
		case []string:
			if len(v) > 0 {
				return false
			}
		}
	}
	return true
}

func flattenDevicePostureVersion(v *cloudconnexa.DevicePostureVersion) []interface{} {
	if v == nil {
		return []interface{}{}
	}
	return []interface{}{map[string]interface{}{
		"version":   v.Version,
		"condition": v.Condition,
	}}
}

func flattenDevicePostureWindows(w *cloudconnexa.DevicePostureWindows) map[string]interface{} {
	if w == nil {
		return nil
	}
	diskEncryption := []interface{}{}
	if w.DiskEncryption != nil {
		diskEncryption = []interface{}{map[string]interface{}{
			"type":   w.DiskEncryption.Type,
			"volume": w.DiskEncryption.Volume,
		}}
	}
	return map[string]interface{}{
		"allowed":                 w.Allowed,
		"version":                 flattenDevicePostureVersion(w.Version),
		"antiviruses":             nonNilStrings(w.Antiviruses),
		"custom_antiviruses":      nonNilStrings(w.CustomAntiviruses),
		"disk_encryption":         diskEncryption,
		"certificate":             w.Certificate,
		"openvpn_connect_version": flattenDevicePostureVersion(w.OpenVPNConnectVersion),
	}
}

func flattenDevicePostureMacOS(mac *cloudconnexa.DevicePostureMacOS) map[string]interface{} {
	if mac == nil {
		return nil
	}
	processes := []interface{}{}
	if mac.Processes != nil {
		condition := mac.Processes.Condition
		if condition == "" {
			condition = cloudconnexa.ProcessConditionOr
		}
		processes = []interface{}{map[string]interface{}{
			"paths":     nonNilStrings(mac.Processes.Paths),
			"condition": condition,
		}}
	}
	return map[string]interface{}{
		"allowed":                 mac.Allowed,
		"version":                 flattenDevicePostureVersion(mac.Version),
		"antiviruses":             nonNilStrings(mac.Antiviruses),
		"disk_encrypted":          mac.DiskEncrypted,
		"certificate":             mac.Certificate,
		"openvpn_connect_version": flattenDevicePostureVersion(mac.OpenVPNConnectVersion),
		"processes":               processes,
	}
}

func flattenDevicePostureLinux(linux *cloudconnexa.DevicePostureLinux) map[string]interface{} {
	if linux == nil {
		return nil
	}
	distributions := make([]interface{}, 0, len(linux.Distributions))
	for _, distribution := range linux.Distributions {
		distributions = append(distributions, map[string]interface{}{
			"name":    distribution.Name,
			"version": flattenDevicePostureVersion(distribution.Version),
		})
	}
	return map[string]interface{}{
		"allowed":        linux.Allowed,
		"kernel_version": flattenDevicePostureVersion(linux.KernelVersion),
		"distribution":   distributions,
	}
}

func flattenDevicePostureMobile(mobile *cloudconnexa.DevicePostureMobile) map[string]interface{} {
	if mobile == nil {
		return nil
	}
	return map[string]interface{}{
		"allowed":                 mobile.Allowed,
		"version":                 flattenDevicePostureVersion(mobile.Version),
		"openvpn_connect_version": flattenDevicePostureVersion(mobile.OpenVPNConnectVersion),
	}
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func quotedList(values []string) string {
	result := ""
	for i, value := range values {
		if i > 0 {
			result += ", "
		}
		result += "`" + value + "`"
	}
	return result
}
