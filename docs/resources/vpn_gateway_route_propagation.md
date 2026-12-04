---
subcategory: "VPN (Site-to-Site)"
layout: "aws"
page_title: "aws_vpn_gateway_route_propagation"
description: |-
  Manages route propagation from a VPN gateway to a route table.
---

[timeouts]: https://developer.hashicorp.com/terraform/plugin/framework/resources/timeouts

# Resource: aws_vpn_gateway_route_propagation

Manages route propagation from a VPN gateway to a route table.
The routes received from the customer gateway over BGP are installed into the route table.

~> **Note** The routes of a VPN gateway can be propagated to one route table of the VPC only.
By default, route propagation is enabled in the main route table of the VPC.
To enable route propagation in another route table, first disable it in the main route table as shown in the [example](#specific-example-route-propagation-to-another-route-table) below.
Otherwise, the creation of this resource fails with the `Propagation.AlreadyEnabled` error.

~> **Note** After this resource is deleted, route propagation is disabled for the VPC.

~> **Note** This resource should not be used with a route table that has the `propagating_vgws` argument set.
If that argument is set, any route propagation not explicitly listed in its value will be removed.

## Example usage

### Basic example

The following example manages route propagation to the main route table of the VPC.

```terraform
resource "aws_vpc" "example" {
  cidr_block = "10.1.0.0/16"
}

data "aws_vpn_gateway" "example" {
  attached_vpc_id = aws_vpc.example.id
}

resource "aws_vpn_gateway_route_propagation" "example" {
  vpn_gateway_id = data.aws_vpn_gateway.example.id
  route_table_id = aws_vpc.example.main_route_table_id
}
```

### Specific example: route propagation to another route table

The following example disables route propagation in the main route table of the VPC using the [`aws_default_route_table`](default_route_table.md) resource and enables it in another route table.
The `depends_on` meta-argument makes Terraform disable route propagation in the main route table first.

```terraform
resource "aws_vpc" "example" {
  cidr_block = "10.1.0.0/16"
}

resource "aws_default_route_table" "example" {
  default_route_table_id = aws_vpc.example.default_route_table_id
}

resource "aws_route_table" "example" {
  vpc_id = aws_vpc.example.id
}

data "aws_vpn_gateway" "example" {
  attached_vpc_id = aws_vpc.example.id
}

resource "aws_vpn_gateway_route_propagation" "example" {
  vpn_gateway_id = data.aws_vpn_gateway.example.id
  route_table_id = aws_route_table.example.id

  depends_on = [aws_default_route_table.example]
}
```

~> **Note** When Terraform adopts the main route table using the `aws_default_route_table` resource, it removes all routes defined in that route table.
To keep the routes, specify them in the `route` blocks of the `aws_default_route_table` resource.

## Argument reference

The following arguments are required:

* `route_table_id` - (Required, Forces new resource, String) The ID of the route table to propagate routes to.
* `vpn_gateway_id` - (Required, Forces new resource, String) The ID of the VPN gateway to propagate routes from.

## Attribute reference

In addition to all arguments above, the following attributes are exported:

* `id` - (String) The ID of the route propagation, in the `<vpn_gateway_id>_<route_table_id>` form.

## Timeouts

The `timeouts` block allows you to specify [timeouts] for certain actions:

* `create` - (Default `2 minutes`) Used for enabling route propagation.

## Import

Importing of the route propagation is not currently supported.
