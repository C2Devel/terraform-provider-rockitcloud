---
subcategory: "Route 53"
layout: "aws"
page_title: "aws_route53_zone_association"
description: |-
  Associates a VPC with a private hosted zone.
---

[dns]: https://docs.k2.cloud/en/services/dns/overview.html

# Resource: aws_route53_zone_association

Associates a VPC with a private hosted zone.
For more information about hosted zones, see the [user documentation][dns].

Use this resource only if the association must be managed separately from the hosted zone.
In other cases, use the `vpc` blocks of the [`aws_route53_zone`](route53_zone.md) resource.

~> **Note** Do not use this resource together with several `vpc` blocks of the [`aws_route53_zone`](route53_zone.md) resource for the same hosted zone.
A private hosted zone is always created with one `vpc` block, so add `vpc` to `ignore_changes` in the `lifecycle` block of the `aws_route53_zone` resource.
If `vpc` is not ignored, then each plan shows changes.

## Example usage

### Basic example

```terraform
resource "aws_vpc" "example" {
  cidr_block = "10.6.0.0/16"
}

resource "aws_vpc" "secondary" {
  cidr_block = "10.7.0.0/16"
}

resource "aws_route53_zone" "example" {
  name = "example.com"

  vpc {
    vpc_id = aws_vpc.example.id
  }

  lifecycle {
    ignore_changes = [vpc]
  }
}

resource "aws_route53_zone_association" "example" {
  zone_id = aws_route53_zone.example.zone_id
  vpc_id  = aws_vpc.secondary.id
}
```

## Argument reference

The following arguments are required:

* `vpc_id` - (Required, Forces new resource, String) The ID of the VPC to associate with the private hosted zone.
* `zone_id` - (Required, Forces new resource, String) The ID of the private hosted zone.

The following arguments are optional:

* `vpc_region` - (Optional, Forces new resource, String) The region of the VPC.
  If the argument is not specified, then the region from the provider configuration is used.

~> **Note** A private hosted zone must always be associated with at least one VPC.
By default, a private hosted zone can be associated with up to five VPCs.
A VPC cannot be associated with two private hosted zones that have the same name.

## Attribute reference

### Supported attributes

In addition to all arguments above, the following attributes are exported:

* `id` - (String) The ID of the association in the `zone_id:vpc_id:vpc_region` format.

### Unsupported attributes

~> **Note** This attribute may be present in the `terraform.tfstate` file, but it has a preset value and cannot be specified in configuration files.

The following attribute is not currently supported: `owning_account`.

## Timeouts

Timeouts usage for hosted zone associations is not currently supported.

## Import

Hosted zone associations can be imported using the hosted zone ID and the VPC ID separated by a colon (`:`).

In Terraform v1.5.0 or later, use the `import` block, for example:

```terraform
import {
  to = aws_route53_zone_association.example
  id = "z-12345678:vpc-12345678"
}
```

In older Terraform versions, use `terraform import`, for example:

```
$ terraform import aws_route53_zone_association.example z-12345678:vpc-12345678
```

If the VPC is in a region other than the region from the provider configuration, then add the VPC region to the end of the ID, for example, `z-12345678:vpc-12345678:ru-msk`.
