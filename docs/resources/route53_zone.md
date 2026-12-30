---
subcategory: "Route 53"
layout: "aws"
page_title: "aws_route53_zone"
description: |-
  Manages a hosted zone.
---

[default-tags]: https://registry.terraform.io/providers/hashicorp/aws/latest/docs#default_tags-configuration-block
[dns]: https://docs.k2.cloud/en/services/dns/overview.html

# Resource: aws_route53_zone

Manages a hosted zone.
For more information about hosted zones, see the [user documentation][dns].

~> **Note** Do not use `vpc` blocks together with [`aws_route53_zone_association`](route53_zone_association.md) resources for the same hosted zone.
If both are used, then each plan shows changes.
To manage additional associations using the `aws_route53_zone_association` resource, add `vpc` to `ignore_changes` in the `lifecycle` block of the `aws_route53_zone` resource.

## Example usage

### Basic example

```terraform
resource "aws_route53_zone" "example" {
  name = "example.com"
}
```

### Specific example: public subdomain zone

A subdomain zone requires an [`aws_route53_record`](route53_record.md) resource of the `NS` type in the parent zone.

~> **Note** This example uses the hosted zone from the [Basic example](#basic-example) as the parent zone.

```terraform
resource "aws_route53_zone" "subdomain" {
  name = "dev.example.com"

  tags = {
    Environment = "dev"
  }
}

resource "aws_route53_record" "example" {
  zone_id = aws_route53_zone.example.zone_id
  name    = "dev.example.com"
  type    = "NS"
  ttl     = 30
  records = aws_route53_zone.subdomain.name_servers
}
```

### Specific example: private zone associated with several VPCs

```terraform
resource "aws_vpc" "example" {
  cidr_block = "10.1.0.0/16"
}

resource "aws_vpc" "secondary" {
  cidr_block = "10.2.0.0/16"
}

resource "aws_route53_zone" "example" {
  name = "example.com"

  vpc {
    vpc_id = aws_vpc.example.id
  }

  vpc {
    vpc_id = aws_vpc.secondary.id
  }
}
```

## Argument reference

The following arguments are required:

* `name` - (Required, Forces new resource, String) The name of the hosted zone.
    * _Value length:_ From 1 to 1024 symbols

The following arguments are optional:

* `comment` - (Optional, Editable, String) The comment for the hosted zone.
    * _Default value:_ `Managed by Terraform`
    * _Value length:_ From 0 to 256 symbols
* `force_destroy` - (Optional, Editable, Boolean) Indicates whether to delete all records in the hosted zone, including records managed outside of Terraform, when the hosted zone is deleted.
    * _Default value:_ `false`
* `tags` - (Optional, Editable, Map of strings) Key-value pairs to assign to the hosted zone.
  If the [`default_tags` configuration block][default-tags] is used within a provider configuration, the tags with matching keys will overwrite those defined at the provider level.
* `vpc` - (Optional, Editable, [Block](#vpc)) The VPC to associate with the private hosted zone.
  To associate several VPCs, specify several blocks.

    ~> **Note** A private hosted zone must always be associated with at least one VPC.
    By default, a private hosted zone can be associated with up to five VPCs.
    A VPC cannot be associated with two private hosted zones that have the same name.

    ~> **Note** A VPC associated with a hosted zone cannot be deleted.
    By default, Terraform deletes a VPC before updating the hosted zone that references this VPC.
    To remove a `vpc` block and delete the VPC in the same run, set the argument `create_before_destroy` value to `true` in the `lifecycle` block of the [`aws_vpc`](vpc.md) resource before removing the VPC from the configuration.
    Otherwise, remove the `vpc` block and delete the VPC in two separate runs.

### vpc

The following arguments are required:

* `vpc_id` - (Required, Editable, String) The ID of the VPC.

The following arguments are optional:

* `vpc_region` - (Optional, Editable, String) The region of the VPC.
  If the argument is not specified, then the region from the provider configuration is used.

## Attribute reference

### Supported attributes

In addition to all arguments above, the following attributes are exported:

* `arn` - (String) The Amazon Resource Name (ARN) of the hosted zone.
* `id` - (String) The ID of the hosted zone.
* `name_servers` - (List of strings) The name servers of the hosted zone.
  The list is empty for a private hosted zone.
* `tags_all` - (Map of strings) Key-value pairs assigned to the hosted zone, including any tags inherited from the [`default_tags` configuration block][default-tags] if used within a provider configuration.
* `zone_id` - (String) The ID of the hosted zone.

### Unsupported attributes

~> **Note** This attribute may be present in the `terraform.tfstate` file, but it has a preset value and cannot be specified in configuration files.

The following attribute is not currently supported: `delegation_set_id`.

## Timeouts

Timeouts usage for hosted zones is not currently supported.

## Import

In Terraform v1.5.0 or later, hosted zones can be imported using `id` in the `import` block, for example:

```terraform
import {
  to = aws_route53_zone.example
  id = "z-12345678"
}
```

In older Terraform versions, hosted zones can be imported using `terraform import`, for example:

```
$ terraform import aws_route53_zone.example z-12345678
```
