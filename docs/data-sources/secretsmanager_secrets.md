---
subcategory: "Secrets Manager"
layout: "aws"
page_title: "aws_secretsmanager_secrets"
description: |-
  Provides information about Secrets Manager secrets.
---

# Data Source: aws_secretsmanager_secrets

Provides information about Secrets Manager secrets.

## Example Usage

```terraform
data "aws_secretsmanager_secrets" "example" {}
```

## Argument Reference

The following arguments are supported:

* `include_planned_deletion` - (Optional) Whether to include secrets scheduled for deletion. Defaults to `false`.
* `sort_by` - (Optional) The field to sort the results by. Valid values are `created-date`, `last-accessed-date`, `last-changed-date`, `name`.

## Attribute Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The region of the secrets.
* `arns` - Set of ARNs of the secrets.
* `names` - Set of names of the secrets.
