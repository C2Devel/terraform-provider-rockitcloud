---
subcategory: "PaaS"
layout: "aws"
page_title: "aws_paas_kafka_acl"
description: |-
  Manages an ACL of a PaaS Kafka service.
---

# Resource: aws_paas_kafka_acl

Manages an ACL binding of a PaaS Kafka service with ACL authorization enabled
(`authz = true`, see [Kafka authentication](paas_service.md#kafka-authentication)).

The cloud API does not manage Kafka ACLs, so the provider connects to the Kafka Admin API of the service
on behalf of its `super_user`. By default, the connection settings are taken from the service:

* the brokers — the `Apache Kafka (SASL_SSL)` address of the service;
* the user name — `super_user` of the service, and the password — the password of this user returned by the cloud API;
* the SASL mechanism — `sasl_mechanism` of the service;
* the CA certificate of K2 Cloud PaaS for the provider region (built in for `ru-msk`).

~> **Note** The host where Terraform runs must have network access to the brokers.
If the brokers are reachable only through a proxy, set the address in the `kafka_connection` block.

-> **Note** An ACL is applied by the brokers at once and, unlike other operations, does not switch the service
to the `UPDATING` status.

## Example Usage

```terraform
resource "aws_paas_kafka_user" "app" {
  service_id = aws_paas_service.kafka.id
  name       = "svc_app"
  password   = random_password.app.result
}

# Write to topics orders.*
resource "aws_paas_kafka_acl" "app_write" {
  service_id    = aws_paas_service.kafka.id
  resource_type = "topic"
  resource_name = "orders."
  pattern_type  = "prefixed"
  principal     = "User:${aws_paas_kafka_user.app.name}"
  operation     = "write"
}

# Consume with consumer groups app-*
resource "aws_paas_kafka_acl" "app_group" {
  service_id    = aws_paas_service.kafka.id
  resource_type = "group"
  resource_name = "app-"
  pattern_type  = "prefixed"
  principal     = "User:${aws_paas_kafka_user.app.name}"
  operation     = "read"
}
```

### Connection through a proxy

```terraform
resource "aws_paas_kafka_acl" "example" {
  # ...

  kafka_connection {
    bootstrap_servers = ["kafka-proxy.example.internal:32400"]
    tls               = false
  }
}
```

## Argument Reference

The following arguments are supported:

* `host` - (Optional, Forces new resource) The host from which the access is allowed or denied.
    * _Default value:_ `*`
* `kafka_connection` - (Optional) Settings to connect to the Kafka Admin API instead of the settings of the service.
  The structure of this block is [described below](#kafka_connection).
* `operation` - (Required, Forces new resource) The operation.
    * _Valid values:_ `all`, `alter`, `alter_configs`, `cluster_action`, `create`, `delete`, `describe`, `describe_configs`,
      `idempotent_write`, `read`, `write`
* `pattern_type` - (Optional, Forces new resource) The resource name pattern: `literal` matches the name exactly
  (`*` matches any name), `prefixed` matches the names that start with `resource_name`.
    * _Valid values:_ `literal`, `prefixed`
    * _Default value:_ `literal`
* `permission_type` - (Optional, Forces new resource) Whether the operation is allowed or denied.
    * _Valid values:_ `allow`, `deny`
    * _Default value:_ `allow`
* `principal` - (Required, Forces new resource) The principal in the format `User:<name>`. `User:*` means any user.
* `resource_name` - (Required, Forces new resource) The name of the resource. For `resource_type = "cluster"`, use `kafka-cluster`.
* `resource_type` - (Required, Forces new resource) The type of the resource.
    * _Valid values:_ `cluster`, `group`, `topic`, `transactional_id`
* `service_id` - (Required, Forces new resource) The ID of the PaaS Kafka service.

### kafka_connection

The `kafka_connection` block has the following structure:

* `bootstrap_servers` - (Optional) List of broker addresses in the format `<host>:<port>`.
* `ca_cert` - (Optional) The CA certificate in the PEM format to verify the certificates of the brokers.
  Required for regions other than `ru-msk`.
* `password` - (Optional) The password of `username`. This argument is sensitive.
* `tls` - (Optional) Whether TLS is used, for example, `false` for a proxy that connects to the brokers over TLS itself.
    * _Default value:_ `true`
* `username` - (Optional) The user name to use instead of `super_user` of the service. Requires `password`.

## Attribute Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of the ACL in the format
  `<service_id>/<resource_type>/<pattern_type>/<principal>/<host>/<operation>/<permission_type>/<resource_name>`.

## Timeouts

The `timeouts` block allows you to specify [timeouts](https://www.terraform.io/docs/configuration/blocks/resources/syntax.html#operation-timeouts) for certain actions:

* `create` - (Default `5 minutes`) How long to wait for the ACL to be created.
* `delete` - (Default `5 minutes`) How long to wait for the ACL to be deleted.

## Import

Kafka ACLs can be imported using `id`, e.g.,

```
$ terraform import aws_paas_kafka_acl.example fm-cluster-12345678/topic/prefixed/User:svc_app/*/write/allow/orders.
```
