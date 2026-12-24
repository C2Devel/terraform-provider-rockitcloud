---
subcategory: "Transit Gateway"
layout: "aws"
page_title: "aws_ec2_transit_gateway_default_route_table_propagation"
description: |-
  Sets the default propagation route table of a transit gateway.
---

[default-rtb]: https://docs.k2.cloud/en/services/interconnect/tgw/tgw.html#associatedefaulttgwroutetable
[timeouts]: https://developer.hashicorp.com/terraform/plugin/framework/resources/timeouts

# Resource: aws_ec2_transit_gateway_default_route_table_propagation

Sets the default propagation route table of a transit gateway.
Routes from new transit gateway attachments are propagated to this route table automatically.
For details, see the [user documentation][default-rtb].

~> **Note** Changing the default propagation route table affects new attachments only.
Routes from existing attachments are still propagated to the previous route table.
To propagate routes from an existing attachment to another route table, use the [`aws_ec2_transit_gateway_route_table_propagation`](ec2_transit_gateway_route_table_propagation.md) resource.

~> **Note** If the default route propagation is disabled for the transit gateway, this resource enables it.
Do not set the argument `default_route_table_propagation` value to `disable` in the [`aws_ec2_transit_gateway`](ec2_transit_gateway.md) resource for the same transit gateway.
Otherwise, the two resources conflict and each plan shows changes.

~> **Note** If the argument `transit_gateway_default_route_table_propagation` value is set to `true` in an [`aws_ec2_transit_gateway_vpc_attachment`](ec2_transit_gateway_vpc_attachment.md) resource of the same transit gateway, route propagation from that attachment to the new default propagation route table is also enabled on the next apply.
Routes from the attachment are then propagated to both the previous and the new route table.

~> **Note** After this resource is deleted, the transit gateway returns to the default propagation route table that was set before the resource was created.
If the default route propagation was disabled before, it is disabled again.

## Example usage

### Basic example

```terraform
resource "aws_ec2_transit_gateway" "example" {
  description = "tf example"
}

resource "aws_ec2_transit_gateway_route_table" "example" {
  transit_gateway_id = aws_ec2_transit_gateway.example.id
}

resource "aws_ec2_transit_gateway_default_route_table_propagation" "example" {
  transit_gateway_id             = aws_ec2_transit_gateway.example.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.example.id
}
```

## Argument reference

* `transit_gateway_id` - (Required, Forces new resource, String) The ID of the transit gateway.
* `transit_gateway_route_table_id` - (Required, Editable, String) The ID of the transit gateway route table to set as the default propagation route table.

## Attribute reference

In addition to all arguments above, the following attributes are exported:

* `id` - (String) The ID of the transit gateway.
* `original_default_route_table_id` - (String) The ID of the default propagation route table that the transit gateway used before this resource was created.
  The value is empty if the default route propagation was disabled.

## Timeouts

The `timeouts` block allows you to specify [timeouts] for certain actions:

* `create` - (Default `10 minutes`) How long to wait for the default propagation route table to be set.
* `update` - (Default `10 minutes`) How long to wait for the default propagation route table to be changed.
* `delete` - (Default `10 minutes`) How long to wait for the previous default propagation route table to be restored.

## Import

Importing of the default route table propagation is not currently supported.
