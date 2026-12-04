# VPN Connection Example

The VPN example creates a VPC with a subnet, a customer gateway and a high-availability VPN connection between them.
The VPN connection has two tunnels with dynamic routing over BGP.
Two tunnels require a region with at least two availability zones.
The routes received from the customer gateway are propagated to the route table of the subnet.
Route propagation can be enabled in one route table of the VPC only, so the example disables it in the main route table first.

The example takes credentials from a `c2rc.sh` file.
Get the file for your project and place it in this directory before running the example.

Running the example:

```shell
$ terraform init
$ terraform apply -var="customer_gateway_ip=198.51.100.10"
```

The addresses and the BGP ASN to configure on the device in the remote network are printed in the `tunnels` output.
To get the preshared keys of the tunnels, run:

```shell
$ terraform output preshared_keys
```

Destroying the example:

```shell
$ terraform destroy -var="customer_gateway_ip=198.51.100.10"
```

Instead of using `-var`, you can copy `terraform.tfvars.example` to `terraform.tfvars` and use it to specify variable values.
