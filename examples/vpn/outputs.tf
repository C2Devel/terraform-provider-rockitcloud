output "vpn_connection_id" {
  description = "The ID of the VPN connection."
  value       = aws_vpn_connection.example.id
}

output "tunnels" {
  description = "The parameters of the VPN tunnels to configure on the customer gateway."
  value = {
    tunnel1 = {
      vpn_gateway_address        = aws_vpn_connection.example.tunnel1_address
      vpn_gateway_inside_address = aws_vpn_connection.example.tunnel1_vgw_inside_address
      customer_inside_address    = aws_vpn_connection.example.tunnel1_cgw_inside_address
      vpn_gateway_bgp_asn        = aws_vpn_connection.example.tunnel1_bgp_asn
    }
    tunnel2 = {
      vpn_gateway_address        = aws_vpn_connection.example.tunnel2_address
      vpn_gateway_inside_address = aws_vpn_connection.example.tunnel2_vgw_inside_address
      customer_inside_address    = aws_vpn_connection.example.tunnel2_cgw_inside_address
      vpn_gateway_bgp_asn        = aws_vpn_connection.example.tunnel2_bgp_asn
    }
  }
}

output "preshared_keys" {
  description = "The preshared keys of the VPN tunnels."
  sensitive   = true
  value = {
    tunnel1 = aws_vpn_connection.example.tunnel1_preshared_key
    tunnel2 = aws_vpn_connection.example.tunnel2_preshared_key
  }
}
