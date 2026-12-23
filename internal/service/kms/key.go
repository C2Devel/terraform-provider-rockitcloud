package kms

import (
	"fmt"
	"log"
	"strings"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/kms"
	"github.com/hashicorp/aws-sdk-go-base/v2/awsv1shim/v2/tfawserr"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/structure"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	tftags "github.com/hashicorp/terraform-provider-aws/internal/tags"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

func ResourceKey() *schema.Resource {
	return &schema.Resource{
		Create: resourceKeyCreate,
		Read:   resourceKeyRead,
		Update: resourceKeyUpdate,
		Delete: resourceKeyDelete,

		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},

		Schema: map[string]*schema.Schema{
			"arn": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"customer_master_key_spec": {
				Type:         schema.TypeString,
				Optional:     true,
				ForceNew:     true,
				Default:      kms.CustomerMasterKeySpecSymmetricDefault,
				ValidateFunc: validation.StringInSlice([]string{kms.CustomerMasterKeySpecSymmetricDefault}, false),
			},
			"deletion_window_in_days": {
				Type:         schema.TypeInt,
				Optional:     true,
				ValidateFunc: validation.IntBetween(7, 30),
			},
			"description": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.StringLenBetween(0, 8192),
			},
			"enable_key_rotation": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  false,
			},
			"is_enabled": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"key_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

func resourceKeyCreate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).KMSConn

	input := &kms.CreateKeyInput{
		CustomerMasterKeySpec: aws.String(d.Get("customer_master_key_spec").(string)),
	}

	if v, ok := d.GetOk("description"); ok {
		input.Description = aws.String(v.(string))
	}

	log.Printf("[DEBUG] Creating KMS Key: %s", input)

	output, err := conn.CreateKey(input)

	if err != nil {
		return fmt.Errorf("error creating KMS Key: %w", err)
	}

	if output == nil || output.KeyMetadata == nil {
		return fmt.Errorf("error creating KMS Key: empty result")
	}

	d.SetId(aws.StringValue(output.KeyMetadata.KeyId))

	// The KMS service enables rotation for every key created,
	// so rotation is disabled explicitly unless it is requested.
	if !d.Get("enable_key_rotation").(bool) {
		if err := updateKeyRotationEnabled(conn, d.Id(), false); err != nil {
			return err
		}
	}

	// Rotation can only be managed for enabled keys, so the key is disabled afterwards.
	if !d.Get("is_enabled").(bool) {
		if err := updateKeyEnabled(conn, d.Id(), false); err != nil {
			return err
		}
	}

	return resourceKeyRead(d, meta)
}

func resourceKeyRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*conns.AWSClient)
	conn := client.KMSConn

	keyID := KeyIDFromARNOrAliasName(d.Id())

	key, err := findKeyWithRotation(conn, keyID, d.IsNewResource())

	if !d.IsNewResource() && tfresource.NotFound(err) {
		log.Printf("[WARN] KMS Key (%s) not found, removing from state", d.Id())
		d.SetId("")
		return nil
	}

	if err != nil {
		return fmt.Errorf("error reading KMS Key (%s): %w", d.Id(), err)
	}

	d.SetId(aws.StringValue(key.metadata.KeyId))

	d.Set("arn", KeyARN(client.Partition, client.Region, client.AccountID, d.Id()))
	d.Set("customer_master_key_spec", kms.CustomerMasterKeySpecSymmetricDefault)
	d.Set("description", key.metadata.Description)
	d.Set("enable_key_rotation", key.rotation)
	d.Set("is_enabled", aws.BoolValue(key.metadata.Enabled))
	d.Set("key_id", key.metadata.KeyId)

	return nil
}

func resourceKeyUpdate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).KMSConn

	if hasChange, enabled := d.HasChange("is_enabled"), d.Get("is_enabled").(bool); hasChange && enabled {
		// Enable before any attributes are modified because we cannot modify disabled keys.
		if err := updateKeyEnabled(conn, d.Id(), enabled); err != nil {
			return err
		}
	}

	if d.HasChange("enable_key_rotation") {
		if err := updateKeyRotationEnabled(conn, d.Id(), d.Get("enable_key_rotation").(bool)); err != nil {
			return err
		}
	}

	if d.HasChange("description") {
		if err := updateKeyDescription(conn, d.Id(), d.Get("description").(string)); err != nil {
			return err
		}
	}

	if hasChange, enabled := d.HasChange("is_enabled"), d.Get("is_enabled").(bool); hasChange && !enabled {
		// Only disable after all attributes have been modified because we cannot modify disabled keys.
		if err := updateKeyEnabled(conn, d.Id(), enabled); err != nil {
			return err
		}
	}

	return resourceKeyRead(d, meta)
}

func resourceKeyDelete(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).KMSConn

	input := &kms.ScheduleKeyDeletionInput{
		KeyId: aws.String(KeyIDFromARNOrAliasName(d.Id())),
	}

	if v, ok := d.GetOk("deletion_window_in_days"); ok {
		input.PendingWindowInDays = aws.Int64(int64(v.(int)))
	}

	log.Printf("[DEBUG] Deleting KMS Key: (%s)", d.Id())

	_, err := conn.ScheduleKeyDeletion(input)

	if tfawserr.ErrCodeEquals(err, kms.ErrCodeNotFoundException) {
		return nil
	}

	// The key is already scheduled for deletion, nothing to do.
	if err != nil && strings.Contains(err.Error(), "is pending deletion") {
		return nil
	}

	if err != nil {
		return fmt.Errorf("error deleting KMS Key (%s): %w", d.Id(), err)
	}

	// The key is deleted by the KMS service when the pending window is over.
	// Until then it is in the PendingDeletion state which is treated as deleted by the provider.

	return nil
}

type keyWithRotation struct {
	metadata *kms.KeyMetadata
	rotation bool
}

func findKeyWithRotation(conn *kms.KMS, keyID string, isNewResource bool) (*keyWithRotation, error) {
	outputRaw, err := tfresource.RetryWhenNewResourceNotFound(PropagationTimeout, func() (interface{}, error) {
		metadata, err := FindKeyByID(conn, keyID)

		if err != nil {
			return nil, err
		}

		rotation, err := FindKeyRotationEnabledByKeyID(conn, keyID)

		if err != nil {
			return nil, err
		}

		return &keyWithRotation{
			metadata: metadata,
			rotation: aws.BoolValue(rotation),
		}, nil
	}, isNewResource)

	if err != nil {
		return nil, err
	}

	return outputRaw.(*keyWithRotation), nil
}

func updateKeyDescription(conn *kms.KMS, keyID string, description string) error {
	input := &kms.UpdateKeyDescriptionInput{
		Description: aws.String(description),
		KeyId:       aws.String(keyID),
	}

	log.Printf("[DEBUG] Updating KMS Key description: %s", input)

	_, err := tfresource.RetryWhenAWSErrCodeEquals(PropagationTimeout, func() (interface{}, error) {
		return conn.UpdateKeyDescription(input)
	}, kms.ErrCodeNotFoundException)

	if err != nil {
		return fmt.Errorf("error updating KMS Key (%s) description: %w", keyID, err)
	}

	return nil
}

func updateKeyEnabled(conn *kms.KMS, keyID string, enabled bool) error {
	log.Printf("[DEBUG] Updating KMS Key (%s) key enabled: %t", keyID, enabled)

	_, err := tfresource.RetryWhenAWSErrCodeEquals(PropagationTimeout, func() (interface{}, error) {
		if enabled {
			return conn.EnableKey(&kms.EnableKeyInput{
				KeyId: aws.String(keyID),
			})
		}

		return conn.DisableKey(&kms.DisableKeyInput{
			KeyId: aws.String(keyID),
		})
	}, kms.ErrCodeNotFoundException)

	if err != nil {
		return fmt.Errorf("error updating KMS Key (%s) key enabled (%t): %w", keyID, enabled, err)
	}

	return nil
}

func updateKeyPolicy(conn *kms.KMS, keyID string, policy string, bypassPolicyLockoutSafetyCheck bool) error {
	policy, err := structure.NormalizeJsonString(policy)

	if err != nil {
		return fmt.Errorf("policy contains invalid JSON: %w", err)
	}

	updateFunc := func() (interface{}, error) {
		input := &kms.PutKeyPolicyInput{
			BypassPolicyLockoutSafetyCheck: aws.Bool(bypassPolicyLockoutSafetyCheck),
			KeyId:                          aws.String(keyID),
			Policy:                         aws.String(policy),
			PolicyName:                     aws.String(PolicyNameDefault),
		}

		log.Printf("[DEBUG] Updating KMS Key policy: %s", input)

		return conn.PutKeyPolicy(input)
	}

	_, err = tfresource.RetryWhenAWSErrCodeEquals(PropagationTimeout, updateFunc, kms.ErrCodeNotFoundException, kms.ErrCodeMalformedPolicyDocumentException)

	if err != nil {
		return fmt.Errorf("error updating KMS Key (%s) policy: %w", keyID, err)
	}

	// Wait for propagation since KMS is eventually consistent.
	err = WaitKeyPolicyPropagated(conn, keyID, policy)

	if err != nil {
		return fmt.Errorf("error waiting for KMS Key (%s) policy propagation: %w", keyID, err)
	}

	return nil
}

func updateKeyRotationEnabled(conn *kms.KMS, keyID string, enabled bool) error {
	log.Printf("[DEBUG] Updating KMS Key (%s) key rotation enabled: %t", keyID, enabled)

	_, err := tfresource.RetryWhenAWSErrCodeEquals(PropagationTimeout, func() (interface{}, error) {
		if enabled {
			return conn.EnableKeyRotation(&kms.EnableKeyRotationInput{
				KeyId: aws.String(keyID),
			})
		}

		return conn.DisableKeyRotation(&kms.DisableKeyRotationInput{
			KeyId: aws.String(keyID),
		})
	}, kms.ErrCodeNotFoundException)

	if err != nil {
		return fmt.Errorf("error updating KMS Key (%s) key rotation enabled (%t): %w", keyID, enabled, err)
	}

	return nil
}

// kmsKey and findKey are used by the aws_kms_replica_key and aws_kms_replica_external_key
// resources which are not supported by Rockit Cloud.
type kmsKey struct {
	metadata *kms.KeyMetadata
	policy   string
	rotation *bool
	tags     tftags.KeyValueTags
}

func findKey(conn *kms.KMS, keyID string, isNewResource bool) (*kmsKey, error) {
	// Wait for propagation since KMS is eventually consistent.
	outputRaw, err := tfresource.RetryWhenNewResourceNotFound(PropagationTimeout, func() (interface{}, error) {
		var err error
		var key kmsKey

		key.metadata, err = FindKeyByID(conn, keyID)

		if err != nil {
			return nil, fmt.Errorf("error reading KMS Key (%s): %w", keyID, err)
		}

		policy, err := FindKeyPolicyByKeyIDAndPolicyName(conn, keyID, PolicyNameDefault)

		if err != nil {
			return nil, fmt.Errorf("error reading KMS Key (%s) policy: %w", keyID, err)
		}

		key.policy, err = structure.NormalizeJsonString(aws.StringValue(policy))

		if err != nil {
			return nil, fmt.Errorf("policy contains invalid JSON: %w", err)
		}

		if aws.StringValue(key.metadata.Origin) == kms.OriginTypeAwsKms {
			key.rotation, err = FindKeyRotationEnabledByKeyID(conn, keyID)

			if err != nil {
				return nil, fmt.Errorf("error reading KMS Key (%s) rotation enabled: %w", keyID, err)
			}
		}

		key.tags, err = ListTags(conn, keyID)

		if tfawserr.ErrCodeEquals(err, kms.ErrCodeNotFoundException) {
			return nil, &resource.NotFoundError{LastError: err}
		}

		if err != nil {
			return nil, fmt.Errorf("error listing tags for KMS Key (%s): %w", keyID, err)
		}

		return &key, nil
	}, isNewResource)

	if err != nil {
		return nil, err
	}

	return outputRaw.(*kmsKey), nil
}
