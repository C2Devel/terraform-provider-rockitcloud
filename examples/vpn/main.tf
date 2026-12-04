resource "aws_vpc" "example" {
  cidr_block = "10.0.0.0/16"

  tags = {
    Name = "terraform-vpn-example"
  }
}

resource "aws_subnet" "example" {
  cidr_block = "10.0.0.0/24"
  vpc_id     = aws_vpc.example.id

  tags = {
    Name = "terraform-vpn-example"
  }
}

# By default, route propagation is enabled in the main route table of the VPC.
# Adopting the main route table without the propagating_vgws argument disables it there.
resource "aws_default_route_table" "example" {
  default_route_table_id = aws_vpc.example.default_route_table_id

  tags = {
    Name = "terraform-vpn-example"
  }
}

resource "aws_route_table" "example" {
  vpc_id = aws_vpc.example.id

  tags = {
    Name = "terraform-vpn-example"
  }
}

resource "aws_route_table_association" "example" {
  subnet_id      = aws_subnet.example.id
  route_table_id = aws_route_table.example.id
}

resource "aws_customer_gateway" "example" {
  bgp_asn    = var.customer_gateway_bgp_asn
  ip_address = var.customer_gateway_ip
  type       = "ipsec.1"

  tags = {
    Name = "terraform-vpn-example"
  }
}

# Each VPC has its own VPN gateway.
resource "aws_vpn_connection" "example" {
  vpc_id              = aws_vpc.example.id
  customer_gateway_id = aws_customer_gateway.example.id
  type                = aws_customer_gateway.example.type

  tunnel1_ike_versions = ["ikev2"]
  tunnel2_ike_versions = ["ikev2"]

  tags = {
    Name = "terraform-vpn-example"
  }
}

# The routes of the VPN gateway can be propagated to one route table of the VPC only.
# The depends_on meta-argument makes Terraform disable route propagation in the main route table first.
resource "aws_vpn_gateway_route_propagation" "example" {
  vpn_gateway_id = aws_vpn_connection.example.vpn_gateway_id
  route_table_id = aws_route_table.example.id

  depends_on = [aws_default_route_table.example]
}
