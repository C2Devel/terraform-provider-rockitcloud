variable "region" {
  description = "The region to create the infrastructure in."
  type        = string
  default     = "ru-msk"
}

variable "customer_gateway_ip" {
  description = "The public IP address of the device in the remote network."
  type        = string
}

variable "customer_gateway_bgp_asn" {
  description = "The BGP ASN of the remote network."
  type        = number
  default     = 65000
}
