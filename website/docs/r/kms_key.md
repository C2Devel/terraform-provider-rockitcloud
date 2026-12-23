---
subcategory: "KMS (Key Management)"
layout: "aws"
page_title: "aws_kms_key"
description: |-
  Manages a KMS key.
---

[key-rotation]: http://docs.aws.amazon.com/kms/latest/developerguide/rotate-keys.html

# Resource: aws_kms_key

Manages a KMS key.

## Example Usage

```terraform
resource "aws_kms_key" "a" {
  description             = "KMS key 1"
  deletion_window_in_days = 10
}
```

## Argument Reference

The following arguments are supported:

* `description` - (Optional) The description of the key.
* `customer_master_key_spec` - (Optional) Specifies whether the key contains a symmetric key or an asymmetric key pair and the encryption algorithms or signing algorithms that the key supports.
Only `SYMMETRIC_DEFAULT` is supported. Defaults to `SYMMETRIC_DEFAULT`.
* `deletion_window_in_days` - (Optional) The waiting period, specified in number of days. After the waiting period ends, the key is deleted.
If you specify a value, it must be between `7` and `30`, inclusive. If you do not specify a value, it defaults to `30`.
* `is_enabled` - (Optional) Specifies whether the key is enabled. Defaults to `true`.
* `enable_key_rotation` - (Optional) Specifies whether [key rotation][key-rotation] is enabled. Defaults to `false`.

~> **Note:** Key policies, tags, grants, multi-Region keys, asymmetric keys and imported key material are not supported.
A key cannot be restored after deletion is scheduled: the deletion is performed by the cloud when the waiting period is over.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

* `arn` - The Amazon Resource Name (ARN) of the key.
* `key_id` - The globally unique identifier for the key.

## Import

KMS Keys can be imported using the `key_id`, e.g.,

```
$ terraform import aws_kms_key.a 1234abcd-12ab-34cd-56ef-1234567890ab
```
