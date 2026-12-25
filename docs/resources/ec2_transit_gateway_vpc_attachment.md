---
subcategory: "Transit Gateway"
layout: "aws"
page_title: "aws_ec2_transit_gateway_vpc_attachment"
description: |-
  Manages a transit gateway VPC attachment.
---

[default-tags]: https://registry.terraform.io/providers/hashicorp/aws/latest/docs#default_tags-configuration-block

# Resource: aws_ec2_transit_gateway_vpc_attachment

Manages a transit gateway VPC attachment.

## Example Usage

```terraform
resource "aws_vpc" "example" {
  cidr_block = "172.16.0.0/16"

  tags = {
    Name = "tf-vpc"
  }
}

resource "aws_subnet" "example" {
  vpc_id            = aws_vpc.example.id
  cidr_block        = cidrsubnet(aws_vpc.example.cidr_block, 4, 1)
  availability_zone = "ru-msk-vol52"

  tags = {
    Name = "tf-subnet"
  }
}

resource "aws_ec2_transit_gateway" "example" {
  description = "tf example"

  tags = {
    Name = "tf-tgw"
  }
}

resource "aws_ec2_transit_gateway_vpc_attachment" "example" {
  subnet_ids         = [aws_subnet.example.id]
  transit_gateway_id = aws_ec2_transit_gateway.example.id
  vpc_id             = aws_vpc.example.id

  tags = {
    Name = "tf-tgw-vpc-attachment"
  }
}
```

## Argument Reference

The following arguments are supported:

* `subnet_ids` - (Required) List of subnet IDs.

  ~> **Note** Use dedicated subnets without other resources for the attachment, one in each availability zone.
  Inbound network ACL rules and transit gateway route tables do not apply to traffic from the transit gateway to resources in subnets specified in `subnet_ids`.

* `transit_gateway_id` - (Required) The ID of the transit gateway.
* `vpc_id` - (Required) The ID of the VPC.
* `tags` - (Optional)  Map of tags to assign to the transit gateway VPC attachment.
  If a provider [`default_tags` configuration block][default-tags] is used,
  tags with matching keys will overwrite those defined at the provider level.

  ~> **Note** If the `Name` tag is not specified, then the `Name` tag is added automatically with the value `Attachment for <vpc_id>`.
  If the VPC has the `Name` tag, then the value of the VPC `Name` tag is added in parentheses: `Attachment for <vpc_id> (<vpc_name>)`.
  As a result, the next plan shows the removal of this tag.
  To avoid this, specify the `Name` tag explicitly.

* `transit_gateway_default_route_table_association` - (Optional) Indicates whether the transit gateway VPC attachment should be associated with the transit gateway default association route table.
  If the argument is removed from the configuration, then the current association will be kept.
    * _Default value:_ `true`
* `transit_gateway_default_route_table_propagation` - (Optional) Indicates whether the transit gateway VPC attachment should propagate routes to the transit gateway default propagation route table.
  If the argument is removed from the configuration, then the current route propagation will be kept.
    * _Default value:_ `true`

~> **Note** `transit_gateway_default_route_table_association` and `transit_gateway_default_route_table_propagation`
cannot be configured for shared transit gateways.

~> **Note** If the transit gateway has no default association route table, then the `transit_gateway_default_route_table_association` argument defaults to `false` and must not be set to `true`, otherwise each plan shows changes.
If the transit gateway has no default propagation route table, then the `transit_gateway_default_route_table_propagation` argument defaults to `false` and must not be set to `true`, otherwise each plan shows changes.

## Attribute Reference

### Supported attributes

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of the transit gateway attachment.
* `tags_all` - Map of tags assigned to the transit gateway attachment, including those inherited from the provider [`default_tags` configuration block][default-tags].
* `vpc_owner_id` - The ID of the project that owns the VPC.

### Unsupported attributes

~> **Note** These attributes may be present in the `terraform.tfstate` file, but they have preset values and cannot be specified in configuration files.

The following attributes are not currently supported:

`appliance_mode_support`, `dns_support`, `ipv6_support`.

## Import

The transit gateway VPC attachment can be imported using `id`, e.g.,

```
$ terraform import aws_ec2_transit_gateway_vpc_attachment.example tgw-attach-12345678
```
