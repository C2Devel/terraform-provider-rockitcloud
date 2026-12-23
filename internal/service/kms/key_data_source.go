package kms

import (
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/kms"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
)

func DataSourceKey() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceKeyRead,
		Schema: map[string]*schema.Schema{
			"arn": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"aws_account_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"creation_date": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"customer_master_key_spec": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"deletion_date": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"description": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"enabled": {
				Type:     schema.TypeBool,
				Computed: true,
			},
			"key_id": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validKey,
			},
			"key_manager": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"key_state": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

func dataSourceKeyRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*conns.AWSClient)
	conn := client.KMSConn

	keyID := KeyIDFromARNOrAliasName(d.Get("key_id").(string))

	input := &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	}

	output, err := conn.DescribeKey(input)

	if err != nil {
		return fmt.Errorf("error reading KMS Key (%s): %w", keyID, err)
	}

	if output == nil || output.KeyMetadata == nil {
		return fmt.Errorf("error reading KMS Key (%s): empty result", keyID)
	}

	keyMetadata := output.KeyMetadata

	d.SetId(aws.StringValue(keyMetadata.KeyId))

	d.Set("arn", KeyARN(client.Partition, client.Region, client.AccountID, d.Id()))
	d.Set("aws_account_id", client.AccountID)
	if keyMetadata.CreationDate != nil {
		d.Set("creation_date", aws.TimeValue(keyMetadata.CreationDate).Format(time.RFC3339))
	}
	d.Set("customer_master_key_spec", kms.CustomerMasterKeySpecSymmetricDefault)
	if keyMetadata.DeletionDate != nil {
		d.Set("deletion_date", aws.TimeValue(keyMetadata.DeletionDate).Format(time.RFC3339))
	}
	d.Set("description", keyMetadata.Description)
	d.Set("enabled", keyMetadata.Enabled)
	d.Set("key_manager", keyMetadata.KeyManager)
	d.Set("key_state", keyMetadata.KeyState)

	return nil
}
