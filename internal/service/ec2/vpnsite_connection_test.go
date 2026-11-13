package ec2_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/ec2"
	sdkacctest "github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/acctest"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	tfec2 "github.com/hashicorp/terraform-provider-aws/internal/service/ec2"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

func TestAccVPNSiteConnection_basic(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_basic(rName, rBgpAsn, hostOctet),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn),
					acctest.MatchResourceAttrRegionalARN(resourceName, "arn", "ec2", regexp.MustCompile(`vpn-connection/vpn-.+`)),
					resource.TestCheckResourceAttrSet(resourceName, "customer_gateway_configuration"),
					resource.TestCheckResourceAttrPair(resourceName, "customer_gateway_id", "aws_customer_gateway.test", "id"),
					resource.TestCheckResourceAttr(resourceName, "local_ipv4_network_cidr", "0.0.0.0/0"),
					resource.TestCheckResourceAttr(resourceName, "remote_ipv4_network_cidr", "0.0.0.0/0"),
					resource.TestCheckResourceAttr(resourceName, "static_routes_only", "false"),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
					resource.TestCheckResourceAttr(resourceName, "tunnel_inside_ip_version", "ipv4"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_address"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_bgp_asn"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_bgp_holdtime", "30"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_cgw_inside_address"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_ike_versions.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_ike_versions.*", "ikev1"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_inside_cidr"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_dh_group_numbers.#", "6"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_encryption_algorithms.#", "6"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_integrity_algorithms.#", "4"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_lifetime_seconds", "28800"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_dh_group_numbers.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase2_dh_group_numbers.*", "14"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_encryption_algorithms.#", "10"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_integrity_algorithms.#", "4"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_lifetime_seconds", "3600"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_preshared_key"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_replay_window_size", "1024"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_vgw_inside_address"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_address"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_bgp_asn"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_bgp_holdtime", "30"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_cgw_inside_address"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_ike_versions.#", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_inside_cidr"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase1_lifetime_seconds", "28800"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase2_lifetime_seconds", "3600"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_preshared_key"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_replay_window_size", "1024"),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_vgw_inside_address"),
					resource.TestCheckResourceAttr(resourceName, "type", "ipsec.1"),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "2"),
					resource.TestCheckResourceAttrPair(resourceName, "vpc_id", "aws_vpc.test", "id"),
					resource.TestMatchResourceAttr(resourceName, "vpn_gateway_id", regexp.MustCompile(`^vgw-`)),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
		},
	})
}

func TestAccVPNSiteConnection_disappears(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_basic(rName, rBgpAsn, hostOctet),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn),
					acctest.CheckResourceDisappears(acctest.Provider, tfec2.ResourceVPNConnection(), resourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccVPNSiteConnection_tags(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn1, vpn2 ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_tags1(rName, rBgpAsn, hostOctet, "key1", "value1"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn1),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "tags.key1", "value1"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
			{
				Config: testAccVPNConnectionConfig_tags2(rName, rBgpAsn, hostOctet, "key1", "value1updated", "key2", "value2"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					testAccCheckVPNConnectionNotRecreated(&vpn1, &vpn2),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.key1", "value1updated"),
					resource.TestCheckResourceAttr(resourceName, "tags.key2", "value2"),
				),
			},
			{
				Config: testAccVPNConnectionConfig_tags1(rName, rBgpAsn, hostOctet, "key2", "value2"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "tags.key2", "value2"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_tunnel2Options(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccVPNConnectionConfig_tunnel2Options(rName, rBgpAsn, hostOctet),
				ExpectError: regexp.MustCompile(`tunnel2_replay_window_size requires at least one tunnel1_\* argument`),
			},
		},
	})
}

func TestAccVPNSiteConnection_tunnelOptions(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn1, vpn2 ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "1234567", "169.254.254.0/30"),
				ExpectError: regexp.MustCompile(`expected length of \w+ to be in the range \(8 - 64\)`),
			},
			{
				Config:      testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, sdkacctest.RandStringFromCharSet(65, sdkacctest.CharSetAlpha), "169.254.254.0/30"),
				ExpectError: regexp.MustCompile(`expected length of \w+ to be in the range \(8 - 64\)`),
			},
			{
				Config:      testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "01234567", "169.254.254.0/30"),
				ExpectError: regexp.MustCompile(`cannot start with zero character`),
			},
			{
				Config:      testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "1234567!", "169.254.254.0/30"),
				ExpectError: regexp.MustCompile(`can only contain alphanumeric, period and underscore characters`),
			},
			{
				Config: testAccVPNConnectionConfig_tunnelOptions(rName, rBgpAsn, hostOctet, 512),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn1),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_ike_versions.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_ike_versions.*", "ikev2"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_inside_cidr", "169.254.253.0/30"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_dh_group_numbers.#", "2"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase1_dh_group_numbers.*", "19"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase1_dh_group_numbers.*", "20"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_encryption_algorithms.#", "2"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase1_encryption_algorithms.*", "aes_gcm256"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase1_encryption_algorithms.*", "chacha20poly1305"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_integrity_algorithms.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase1_integrity_algorithms.*", "sha512"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase1_lifetime_seconds", "14400"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_dh_group_numbers.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase2_dh_group_numbers.*", "21"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_encryption_algorithms.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase2_encryption_algorithms.*", "aes_gcm256"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_integrity_algorithms.#", "2"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase2_integrity_algorithms.*", "sha384"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel1_phase2_integrity_algorithms.*", "sha512"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_phase2_lifetime_seconds", "1800"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_preshared_key", "Tunnel1.Preshared_Key"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_replay_window_size", "512"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel2_ike_versions.*", "ikev1"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_inside_cidr", "169.254.253.4/30"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase1_dh_group_numbers.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel2_phase1_dh_group_numbers.*", "14"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase1_encryption_algorithms.#", "2"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel2_phase1_encryption_algorithms.*", "aes_ctr128"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel2_phase1_encryption_algorithms.*", "aes256"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase1_lifetime_seconds", "900"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase2_dh_group_numbers.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "tunnel2_phase2_dh_group_numbers.*", "0"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_phase2_lifetime_seconds", "900"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_preshared_key", "Tunnel2.Preshared_Key"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_replay_window_size", "32"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
			// TODO: change modify
			{
				Config: testAccVPNConnectionConfig_tunnelOptions(rName, rBgpAsn, hostOctet, 2048),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					testAccCheckVPNConnectionRecreated(&vpn1, &vpn2),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_replay_window_size", "2048"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_singleTunnel(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "Tunnel1.Preshared_Key", "169.254.254.2/30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel1_address"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_cgw_inside_address", "169.254.254.1"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_inside_cidr", "169.254.254.2/30"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_preshared_key", "Tunnel1.Preshared_Key"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_replay_window_size", "1024"),
					resource.TestCheckResourceAttr(resourceName, "tunnel1_vgw_inside_address", "169.254.254.2"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_address", ""),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_ike_versions.#", "0"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_inside_cidr", ""),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_preshared_key", ""),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_replay_window_size", "0"),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "1"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
		},
	})
}

func TestAccVPNSiteConnection_tunnel1Options(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn1, vpn2, vpn3, vpn4 ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "Tunnel1.Preshared_Key", "169.254.254.2/30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn1),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_address", ""),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "1"),
				),
			},
			{
				Config: testAccVPNConnectionConfig_tunnel1And2Options(rName, rBgpAsn, hostOctet, "169.254.254.2/30", "Tunnel1.Preshared_Key", "Tunnel2.Preshared_Key"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					testAccCheckVPNConnectionRecreated(&vpn1, &vpn2),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_address"),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_preshared_key", "Tunnel2.Preshared_Key"),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "2"),
				),
			},
			{
				Config: testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "Tunnel1.Preshared_Key", "169.254.254.2/30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn3),
					testAccCheckVPNConnectionRecreated(&vpn2, &vpn3),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_address", ""),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "1"),
				),
			},
			{
				Config: testAccVPNConnectionConfig_basic(rName, rBgpAsn, hostOctet),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn4),
					testAccCheckVPNConnectionRecreated(&vpn3, &vpn4),
					resource.TestCheckResourceAttrSet(resourceName, "tunnel2_address"),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "2"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_twoTunnelsSingleAvailabilityZone(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionSingleAvailabilityZone(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccVPNConnectionConfig_basic(rName, rBgpAsn, hostOctet),
				ExpectError: regexp.MustCompile(`NotEnoughResources: VPN connection with two tunnels \(HA\) requires at least two availability zones`),
			},
			{
				Config:      testAccVPNConnectionConfig_tunnel1And2Options(rName, rBgpAsn, hostOctet, "169.254.254.2/30", "Tunnel1.Preshared_Key", "Tunnel2.Preshared_Key"),
				ExpectError: regexp.MustCompile(`NotEnoughResources: VPN connection with two tunnels \(HA\) requires at least two availability zones`),
			},
			{
				Config: testAccVPNConnectionConfig_singleTunnelOptions(rName, rBgpAsn, hostOctet, "Tunnel1.Preshared_Key", "169.254.254.2/30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn),
					resource.TestCheckResourceAttr(resourceName, "tunnel2_address", ""),
					resource.TestCheckResourceAttr(resourceName, "vgw_telemetry.#", "1"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_specifyIPv4(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn1, vpn2 ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_localRemoteIPv4CIDRs(rName, rBgpAsn, hostOctet, "10.111.0.0/16", "10.222.33.0/24"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn1),
					resource.TestCheckResourceAttr(resourceName, "local_ipv4_network_cidr", "10.111.0.0/16"),
					resource.TestCheckResourceAttr(resourceName, "remote_ipv4_network_cidr", "10.222.33.0/24"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
			// TODO: change modify
			{
				Config: testAccVPNConnectionConfig_localRemoteIPv4CIDRs(rName, rBgpAsn, hostOctet, "10.112.0.0/16", "10.222.32.0/24"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					testAccCheckVPNConnectionRecreated(&vpn1, &vpn2),
					resource.TestCheckResourceAttr(resourceName, "local_ipv4_network_cidr", "10.112.0.0/16"),
					resource.TestCheckResourceAttr(resourceName, "remote_ipv4_network_cidr", "10.222.32.0/24"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_vpcID(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)
	resourceName := "aws_vpn_connection.test"
	var vpn1, vpn2 ec2.VpnConnection

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConnectionConfig_gateway(rName, rBgpAsn, hostOctet, "vpc_id", "aws_vpc.test.id"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn1),
					resource.TestCheckResourceAttrPair(resourceName, "vpc_id", "aws_vpc.test", "id"),
					resource.TestCheckResourceAttrPair(resourceName, "vpn_gateway_id", "data.aws_vpn_gateway.test", "id"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"vgw_telemetry"},
			},
			{
				Config: testAccVPNConnectionConfig_gateway(rName, rBgpAsn, hostOctet, "vpn_gateway_id", "data.aws_vpn_gateway.test.id"),
				Check: resource.ComposeTestCheckFunc(
					testAccVPNConnectionExists(resourceName, &vpn2),
					testAccCheckVPNConnectionNotRecreated(&vpn1, &vpn2),
					resource.TestCheckResourceAttrPair(resourceName, "vpc_id", "aws_vpc.test", "id"),
					resource.TestCheckResourceAttrPair(resourceName, "vpn_gateway_id", "data.aws_vpn_gateway.test", "id"),
				),
			},
		},
	})
}

func TestAccVPNSiteConnection_gatewayArgumentsInvalid(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccVPNConnectionConfig_gatewayArguments(""),
				ExpectError: regexp.MustCompile(`one of .vpc_id,vpn_gateway_id. must be specified`),
			},
			{
				Config: testAccVPNConnectionConfig_gatewayArguments(`
  vpc_id         = "vpc-12345678"
  vpn_gateway_id = "vgw-12345678"
`),
				ExpectError: regexp.MustCompile(`only one of .vpc_id,vpn_gateway_id. can be specified`),
			},
			{
				Config: testAccVPNConnectionConfig_gatewayArguments(`
  vpn_gateway_id = "vpc-12345678"
`),
				ExpectError: regexp.MustCompile(`must be ID of VPN gateway, use vpc_id for ID of VPC`),
			},
			{
				Config: testAccVPNConnectionConfig_gatewayArguments(`
  vpc_id = "vgw-12345678"
`),
				ExpectError: regexp.MustCompile(`must be ID of VPC, use vpn_gateway_id for ID of VPN gateway`),
			},
		},
	})
}

func TestAccVPNSiteConnection_duplicate(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	rBgpAsn := sdkacctest.RandIntRange(64512, 65534)
	hostOctet := sdkacctest.RandIntRange(1, 254)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckVPNConnectionTwoTunnels(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckVPNConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccVPNConnectionConfig_duplicate(rName, rBgpAsn, hostOctet),
				ExpectError: regexp.MustCompile(`EC2 VPN Connection \(vpn-.+\) between Customer Gateway \(cgw-.+\) and VPN Gateway \(vgw-.+\) already exists`),
			},
		},
	})
}

func testAccCheckVPNConnectionDestroy(s *terraform.State) error {
	conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "aws_vpn_connection" {
			continue
		}

		_, err := tfec2.FindVPNConnectionByID(conn, rs.Primary.ID)

		if tfresource.NotFound(err) {
			continue
		}

		if err != nil {
			return err
		}

		return fmt.Errorf("EC2 VPN Connection %s still exists", rs.Primary.ID)
	}

	return nil
}

func testAccVPNConnectionExists(n string, v *ec2.VpnConnection) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}

		if rs.Primary.ID == "" {
			return fmt.Errorf("No EC2 VPN Connection ID is set")
		}

		conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

		output, err := tfec2.FindVPNConnectionByID(conn, rs.Primary.ID)

		if err != nil {
			return err
		}

		*v = *output

		return nil
	}
}

func testAccVPNConnectionAvailabilityZoneCount(t *testing.T) int {
	conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

	output, err := conn.DescribeAvailabilityZones(&ec2.DescribeAvailabilityZonesInput{})

	if acctest.PreCheckSkipError(err) {
		t.Skipf("skipping acceptance testing: %s", err)
	}

	if err != nil {
		t.Fatalf("unexpected PreCheck error: %s", err)
	}

	return len(output.AvailabilityZones)
}

func testAccPreCheckVPNConnectionTwoTunnels(t *testing.T) {
	if n := testAccVPNConnectionAvailabilityZoneCount(t); n < 2 {
		t.Skipf("skipping acceptance testing: VPN connection with two tunnels requires at least two availability zones, region has %d", n)
	}
}

func testAccPreCheckVPNConnectionSingleAvailabilityZone(t *testing.T) {
	if n := testAccVPNConnectionAvailabilityZoneCount(t); n != 1 {
		t.Skipf("skipping acceptance testing: region with single availability zone is required, region has %d", n)
	}
}

func testAccCheckVPNConnectionNotRecreated(before, after *ec2.VpnConnection) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if before, after := aws.StringValue(before.VpnConnectionId), aws.StringValue(after.VpnConnectionId); before != after {
			return fmt.Errorf("Expected EC2 VPN Connection IDs not to change, but got before: %s, after: %s", before, after)
		}

		return nil
	}
}

func testAccCheckVPNConnectionRecreated(before, after *ec2.VpnConnection) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if before, after := aws.StringValue(before.VpnConnectionId), aws.StringValue(after.VpnConnectionId); before == after {
			return fmt.Errorf("Expected EC2 VPN Connection ID to change, but got: %s", before)
		}

		return nil
	}
}

// Each VPC has own VPN gateway.
func testAccVPNConnectionConfig_base(rName string, rBgpAsn, hostOctet int) string {
	return fmt.Sprintf(`
resource "aws_vpc" "test" {
  cidr_block = "10.1.0.0/16"

  tags = {
    Name = %[1]q
  }
}

resource "aws_customer_gateway" "test" {
  bgp_asn    = %[2]d
  ip_address = "178.0.0.%[3]d"
  type       = "ipsec.1"

  tags = {
    Name = %[1]q
  }
}
`, rName, rBgpAsn, hostOctet)
}

func testAccVPNConnectionConfig_basic(rName string, rBgpAsn, hostOctet int) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), `
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"
}
`)
}

func testAccVPNConnectionConfig_tags1(rName string, rBgpAsn, hostOctet int, tagKey1, tagValue1 string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tags = {
    %[1]q = %[2]q
  }
}
`, tagKey1, tagValue1))
}

func testAccVPNConnectionConfig_tags2(rName string, rBgpAsn, hostOctet int, tagKey1, tagValue1, tagKey2, tagValue2 string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tags = {
    %[1]q = %[2]q
    %[3]q = %[4]q
  }
}
`, tagKey1, tagValue1, tagKey2, tagValue2))
}

func testAccVPNConnectionConfig_tunnel2Options(rName string, rBgpAsn, hostOctet int) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), `
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tunnel2_replay_window_size = 512
}
`)
}

func testAccVPNConnectionConfig_tunnelOptions(rName string, rBgpAsn, hostOctet int, tunnel1ReplayWindowSize int) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tunnel1_ike_versions                 = ["ikev2"]
  tunnel1_inside_cidr                  = "169.254.253.0/30"
  tunnel1_phase1_dh_group_numbers      = [19, 20]
  tunnel1_phase1_encryption_algorithms = ["aes_gcm256", "chacha20poly1305"]
  tunnel1_phase1_integrity_algorithms  = ["sha512"]
  tunnel1_phase1_lifetime_seconds      = 14400
  tunnel1_phase2_dh_group_numbers      = [21]
  tunnel1_phase2_encryption_algorithms = ["aes_gcm256"]
  tunnel1_phase2_integrity_algorithms  = ["sha384", "sha512"]
  tunnel1_phase2_lifetime_seconds      = 1800
  tunnel1_preshared_key                = "Tunnel1.Preshared_Key"
  tunnel1_replay_window_size           = %[1]d

  tunnel2_ike_versions                 = ["ikev1"]
  tunnel2_inside_cidr                  = "169.254.253.4/30"
  tunnel2_phase1_dh_group_numbers      = [14]
  tunnel2_phase1_encryption_algorithms = ["aes256", "aes_ctr128"]
  tunnel2_phase1_lifetime_seconds      = 900
  tunnel2_phase2_dh_group_numbers      = [0]
  tunnel2_phase2_lifetime_seconds      = 900
  tunnel2_preshared_key                = "Tunnel2.Preshared_Key"
  tunnel2_replay_window_size           = 32
}
`, tunnel1ReplayWindowSize))
}

func testAccVPNConnectionConfig_singleTunnelOptions(rName string, rBgpAsn, hostOctet int, psk string, tunnelCidr string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tunnel1_inside_cidr   = %[1]q
  tunnel1_preshared_key = %[2]q
}
`, tunnelCidr, psk))
}

func testAccVPNConnectionConfig_tunnel1And2Options(rName string, rBgpAsn, hostOctet int, tunnel1InsideCidr, tunnel1PresharedKey, tunnel2PresharedKey string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  tunnel1_inside_cidr   = %[1]q
  tunnel1_preshared_key = %[2]q

  tunnel2_preshared_key = %[3]q
}
`, tunnel1InsideCidr, tunnel1PresharedKey, tunnel2PresharedKey))
}

func testAccVPNConnectionConfig_localRemoteIPv4CIDRs(rName string, rBgpAsn, hostOctet int, localIpv4Cidr string, remoteIpv4Cidr string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"

  local_ipv4_network_cidr  = %[1]q
  remote_ipv4_network_cidr = %[2]q
}
`, localIpv4Cidr, remoteIpv4Cidr))
}

func testAccVPNConnectionConfig_gateway(rName string, rBgpAsn, hostOctet int, argument, value string) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), fmt.Sprintf(`
data "aws_vpn_gateway" "test" {
  attached_vpc_id = aws_vpc.test.id
}

resource "aws_vpn_connection" "test" {
  %-19[1]s = %[2]s
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"
}
`, argument, value))
}

func testAccVPNConnectionConfig_gatewayArguments(arguments string) string {
	return fmt.Sprintf(`
resource "aws_vpn_connection" "test" {
  customer_gateway_id = "cgw-12345678"
  type                = "ipsec.1"
%[1]s}
`, arguments)
}

func testAccVPNConnectionConfig_duplicate(rName string, rBgpAsn, hostOctet int) string {
	return acctest.ConfigCompose(testAccVPNConnectionConfig_base(rName, rBgpAsn, hostOctet), `
resource "aws_vpn_connection" "test" {
  vpc_id              = aws_vpc.test.id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"
}

resource "aws_vpn_connection" "duplicate" {
  vpn_gateway_id      = aws_vpn_connection.test.vpn_gateway_id
  customer_gateway_id = aws_customer_gateway.test.id
  type                = "ipsec.1"
}
`)
}
