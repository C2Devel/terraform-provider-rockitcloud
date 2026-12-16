---
subcategory: "PaaS"
layout: "aws"
page_title: "aws_paas_kafka_user"
description: |-
  Manages a user of a PaaS Kafka service.
---

# Resource: aws_paas_kafka_user

Manages a SASL/SCRAM user of a PaaS Kafka service.

Kafka users are available in the PaaS environment `paas_v4_4` or later. The cloud creates SCRAM credentials for the user,
which are used when SASL is enabled in the service (see [Kafka authentication](paas_service.md#kafka-authentication)).

-> **Note** Each operation switches the service to the `UPDATING` status until the change is applied.
Operations on users of the same service are performed one at a time, so they are processed sequentially
even if Terraform starts them in parallel.
If the service enters `ERROR` after accepting a deletion, repeat the failed Terraform operation.
The provider keeps the user ID for the retry even if the user has disappeared from the service's user list.

~> **Note** The cloud does not delete the user that is set as `super_user` of the service. To delete it, set `super_user`
to another user first. To manage the super user together with the service, use `super_user_password` of the `kafka` block
of [`aws_paas_service`](paas_service.md#kafka-argument-reference) instead of this resource.

-> **Note** When `authz = true`, use `kafka-acls.sh` as the service's `super_user` to grant access.
Deleting a user leaves its ACLs in place.

## Example Usage

```terraform
resource "aws_paas_service" "kafka" {
  # ...

  kafka {
    version = "3.7.0"

    tls      = true
    external = true
    sasl     = true
  }
}

resource "random_password" "app" {
  length  = 32
  special = false
}

resource "aws_paas_kafka_user" "app" {
  service_id = aws_paas_service.kafka.id
  name       = "svc_app"
  password   = random_password.app.result
}
```

## Argument Reference

The following arguments are supported:

* `name` - (Required, Forces new resource) The Kafka user name.
    * _Constraints:_ 1 to 64 characters: letters, digits, `.`, `_` and `-`.
      The name must not be `ANONYMOUS` or match the names of the cluster nodes (`kafka-<N>`).
* `password` - (Required, Forces new resource) The Kafka user password. This argument is sensitive.
  Passwords cannot contain commas, square brackets, `=` or control characters, or end with a space.
  The cloud does not change passwords of Kafka users, so a new password deletes the user and creates it again.
* `service_id` - (Required, Forces new resource) The ID of the PaaS Kafka service.

## Attribute Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of the resource in the format `<service_id>/<user_id>`.
* `user_id` - The ID of the user in the service.

~> **Note** The cloud API returns the user password in plain text, so the password is restored on import.
The password is stored in the Terraform state.

## Timeouts

The `timeouts` block allows you to specify [timeouts](https://www.terraform.io/docs/configuration/blocks/resources/syntax.html#operation-timeouts) for certain actions:

* `create` - (Default `30 minutes`) How long to wait for the service to be updated after the user is created.
* `delete` - (Default `30 minutes`) How long to wait for the service to be updated after the user is deleted.

~> **Note** The timeout of each user includes the time spent waiting for operations on other users of the same service.
One operation takes one to two minutes, so with the default timeouts create or delete up to about 15 users
of one service per apply, or increase the timeouts.

## Import

Kafka users can be imported using `id`, e.g.,

```
$ terraform import aws_paas_kafka_user.example fm-cluster-12345678/paas-user-12345678
```
