package cloudconnexa

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const cnMaxLength = 64

var validateCN = validation.All(
	validation.StringLenBetween(1, cnMaxLength),
	validation.StringDoesNotMatch(regexp.MustCompile(`^\s|\s$`), "must not start or end with whitespace"),
)

func cnResourceSchema(owner string) *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Optional:     true,
		ValidateFunc: validateCN,
		Description: "The certificate CN that the " + owner + "'s certificate must match when a custom certificate authority is used. " +
			"Up to 64 characters, without leading or trailing whitespace. Several devices and connectors may share a CN. " +
			"Removing it from the configuration removes the CN, including one set outside Terraform.",
	}
}

func cnDataSourceSchema(owner string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Computed:    true,
		Description: "The certificate CN of the " + owner + "; empty when none is set.",
	}
}

func networkConnectorCNSchema() *schema.Schema {
	s := cnResourceSchema("connector")
	s.ConflictsWith = []string{"ipsec_config"}
	s.Description += " Not allowed together with `ipsec_config`."
	return s
}
