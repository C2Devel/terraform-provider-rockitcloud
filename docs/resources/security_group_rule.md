---
subcategory: "VPC (Virtual Private Cloud)"
layout: "aws"
page_title: "aws_security_group_rule"
description: |-
  Manages a security group rule.
---

[protocol-number]: https://www.iana.org/assignments/protocol-numbers/protocol-numbers.xhtml

# Resource: aws_security_group_rule

Manages a security group rule.
Represents a single `ingress` or `egress` group rule, which can be added to external security groups.

~> **Note** Terraform currently provides both a standalone security group rule resource (a single `ingress` or `egress` rule) and an [`aws_security_group`](security_group.md) resource with `ingress` and `egress` rules defined inline.
At this time you cannot use a security group with inline rules in conjunction with any security group rule resources.
Doing so will cause a conflict of rule settings and will overwrite rules.

~> **Note** Setting `protocol` to `all` or `-1` will result in the EC2 API creating a security group rule with all ports open.
This API behavior cannot be controlled by Terraform and may generate warnings in the future.

## Example usage

### Basic example

```terraform
resource "aws_vpc" "example" {
  cidr_block = "10.1.0.0/16"
}

resource "aws_security_group" "example" {
  name        = "allow_tcp"
  description = "Allow TCP inbound traffic"
  vpc_id      = aws_vpc.example.id
}

resource "aws_security_group_rule" "example" {
  type              = "ingress"
  from_port         = 0
  to_port           = 65535
  protocol          = "tcp"
  cidr_blocks       = [aws_vpc.example.cidr_block]
  security_group_id = aws_security_group.example.id
}
```

## Argument reference

The following arguments are required:

* `from_port` - (Required, Forces new resource, Integer) The start of the port range (or ICMP message type number if the `protocol` value is `icmp`).
* `protocol` - (Required, Forces new resource, String) The protocol to match.
    * _Valid values:_ `all`, `icmp`, `tcp`, `udp` or a [protocol number][protocol-number]
    * _Constraints:_ If the value is not `icmp`, `tcp` or `udp`, then the `from_port` and `to_port` values are ignored
* `security_group_id` - (Required, Forces new resource, String) The ID of the security group to apply this rule to.
* `to_port` - (Required, Forces new resource, Integer) The end of the port range (or ICMP message code if the `protocol` value is `icmp`).
* `type` - (Required, Forces new resource, String) The type of the rule being created.
    * _Valid values:_ `egress`, `ingress`

The following arguments are optional:

* `cidr_blocks` - (Optional, Forces new resource, List of strings) The list of CIDR blocks.
    * _Constraints:_ Cannot be specified with `source_security_group_id` or `self`
* `description` - (Optional, Editable, String) The description of the rule.
* `self` - (Optional, Forces new resource, Boolean) Indicates whether the security group itself will be added as a source to this rule.
    * _Default value:_ `false`
    * _Constraints:_ Cannot be specified with `cidr_blocks` or `source_security_group_id`
* `source_security_group_id` - (Optional, Forces new resource, String) The ID of the security group to allow access to/from, depending on the `type`.
    * _Constraints:_ Cannot be specified with `cidr_blocks` or `self`

## Attribute reference

### Supported attributes

In addition to all arguments above, the following attribute is exported:

* `id` - (String) The ID of the security group rule.

### Unsupported attributes

~> **Note** These attributes may be present in the `terraform.tfstate` file, but they have preset values and cannot be specified in configuration files.

The following attributes are not currently supported:

`ipv6_cidr_blocks`, `prefix_list_ids`.

## Timeouts

Timeouts usage for security group rules is not currently supported.

## Import

A security group rule can be imported using the security group ID, `type`, `protocol`, `from_port`, `to_port` and sources (CIDR blocks, `self` or a security group ID) separated by underscores (`_`).
All parts are required.
Security group IDs are case-sensitive.

In Terraform v1.5.0 or later, a security group rule can be imported in the `import` block, for example, an ingress rule for TCP port 8000 with the `10.0.3.0/24` CIDR block:

```terraform
import {
  to = aws_security_group_rule.example
  id = "sg-12345678_ingress_tcp_8000_8000_10.0.3.0/24"
}
```

In older Terraform versions, a security group rule can be imported using `terraform import`, for example, the same rule:

```
$ terraform import aws_security_group_rule.example sg-12345678_ingress_tcp_8000_8000_10.0.3.0/24
```

Import a rule with several CIDR blocks like this:

```
$ terraform import aws_security_group_rule.example sg-12345678_ingress_tcp_80_82_10.0.3.0/24_10.0.4.0/24
```

Import a rule with a security group as a source like this:

```
$ terraform import aws_security_group_rule.example sg-12345678_ingress_tcp_22_22_sg-87654321
```
