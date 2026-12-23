package kms

import (
	"fmt"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
)

func DataSourceAlias() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceAliasRead,
		Schema: map[string]*schema.Schema{
			"arn": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"name": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validNameForDataSource,
			},
			"target_key_arn": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"target_key_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

func dataSourceAliasRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*conns.AWSClient)
	conn := client.KMSConn

	name := AliasNameFromARNOrName(d.Get("name").(string))

	if _, err := FindAliasByName(conn, name); err != nil {
		return fmt.Errorf("error reading KMS Alias (%s): %w", name, err)
	}

	aliasARN := AliasARN(client.Partition, client.Region, client.AccountID, name)

	d.SetId(aliasARN)
	d.Set("arn", aliasARN)

	// The KMS API resolves aliases in DescribeKey, so the target key is described by the alias name
	// to get the key metadata even if the alias is not returned with a target key.
	keyMetadata, err := FindKeyByID(conn, name)

	if err != nil {
		return fmt.Errorf("error reading KMS Key (%s): %w", name, err)
	}

	targetKeyID := aws.StringValue(keyMetadata.KeyId)

	d.Set("target_key_arn", KeyARN(client.Partition, client.Region, client.AccountID, targetKeyID))
	d.Set("target_key_id", targetKeyID)

	return nil
}
