---
subcategory: "KMS (Key Management)"
layout: "aws"
page_title: "aws_kms_key"
description: |-
  Get information on a KMS Key
---

# aws_kms_key

Use this data source to get detailed information about
the specified KMS Key with flexible key id input.
This can be useful to reference key alias
without having to hard code the ARN as input.

## Example Usage

```terraform
data "aws_kms_key" "by_alias" {
  key_id = "alias/my-key"
}

data "aws_kms_key" "by_id" {
  key_id = "1234abcd-12ab-34cd-56ef-1234567890ab"
}
```

## Argument Reference

* `key_id` - (Required) Key identifier which can be one of the following format:
    * Key ID. E.g: `1234abcd-12ab-34cd-56ef-1234567890ab`
    * Key ARN, e.g.: `arn:aws:kms:ru-msk:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab`
    * Alias name. E.g.: `alias/my-key`
    * Alias ARN, e.g.: `arn:aws:kms:ru-msk:111122223333:alias/my-key`

## Attributes Reference

* `id`: The globally unique identifier for the key
* `arn`: The Amazon Resource Name (ARN) of the key
* `aws_account_id`: The account ID of the account that owns the key
* `creation_date`: The date and time when the key was created
* `deletion_date`: The date and time after which the key is deleted. This value is present only when `key_state` is `PendingDeletion`
* `description`: The description of the key
* `enabled`: Specifies whether the key is enabled. When `key_state` is `Enabled` this value is true, otherwise it is false
* `key_manager`: The key's manager. Valid values are `CUSTOMER` and `CLOUD`
* `key_state`: The state of the key. Valid values are `Enabled`, `Disabled` and `PendingDeletion`
* `customer_master_key_spec`: The key spec. Only `SYMMETRIC_DEFAULT` is supported
