---
subcategory: "Transit Gateway"
layout: "aws"
page_title: "aws_ec2_transit_gateway_default_route_table_association"
description: |-
  Sets the default association route table of a transit gateway.
---

[default-rtb]: https://docs.k2.cloud/en/services/interconnect/tgw/tgw.html#associatedefaulttgwroutetable
[timeouts]: https://developer.hashicorp.com/terraform/plugin/framework/resources/timeouts

# Resource: aws_ec2_transit_gateway_default_route_table_association

Sets the default association route table of a transit gateway.
New transit gateway attachments are associated with this route table automatically.
For details, see the [user documentation][default-rtb].

~> **Note** Changing the default association route table affects new attachments only.
Existing attachments remain associated with the previous route table.
To associate an existing attachment with another route table, use the [`aws_ec2_transit_gateway_route_table_association`](ec2_transit_gateway_route_table_association.md) resource.

~> **Note** If the default route table association is disabled for the transit gateway, this resource enables it.
Do not set the argument `default_route_table_association` value to `disable` in the [`aws_ec2_transit_gateway`](ec2_transit_gateway.md) resource for the same transit gateway.
Otherwise, the two resources conflict and each plan shows changes.

~> **Note** Do not set the argument `transit_gateway_default_route_table_association` value to `true` in the [`aws_ec2_transit_gateway_vpc_attachment`](ec2_transit_gateway_vpc_attachment.md) resources of the same transit gateway.
After the default association route table is changed, the next plan for such an attachment shows an update that fails with the `Resource.AlreadyAssociated` error, because an attachment can be associated with one route table only.

~> **Note** After this resource is deleted, the transit gateway returns to the default association route table that was set before the resource was created.
If the default route table association was disabled before, it is disabled again.

## Example usage

### Basic example

```terraform
resource "aws_ec2_transit_gateway" "example" {
  description = "tf example"
}

resource "aws_ec2_transit_gateway_route_table" "example" {
  transit_gateway_id = aws_ec2_transit_gateway.example.id
}

resource "aws_ec2_transit_gateway_default_route_table_association" "example" {
  transit_gateway_id             = aws_ec2_transit_gateway.example.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.example.id
}
```

## Argument reference

* `transit_gateway_id` - (Required, Forces new resource, String) The ID of the transit gateway.
* `transit_gateway_route_table_id` - (Required, Editable, String) The ID of the transit gateway route table to set as the default association route table.

## Attribute reference

In addition to all arguments above, the following attributes are exported:

* `id` - (String) The ID of the transit gateway.
* `original_default_route_table_id` - (String) The ID of the default association route table that the transit gateway used before this resource was created.
  The value is empty if the default route table association was disabled.

## Timeouts

The `timeouts` block allows you to specify [timeouts] for certain actions:

* `create` - (Default `10 minutes`) How long to wait for the default association route table to be set.
* `update` - (Default `10 minutes`) How long to wait for the default association route table to be changed.
* `delete` - (Default `10 minutes`) How long to wait for the previous default association route table to be restored.

## Import

Importing of the default route table association is not currently supported.
