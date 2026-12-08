package ec2

import (
	"reflect"
	"testing"
)

func TestValidSecurityGroupRuleDescription(t *testing.T) {
	validDescriptions := []string{
		"testrule",
		"testRule",
		"testRule 123",
		`testRule 123 ._-:/()#,@[]+=&;{}!$*`,
	}
	for _, v := range validDescriptions {
		_, errors := validSecurityGroupRuleDescription(v, "description")
		if len(errors) != 0 {
			t.Fatalf("%q should be a valid security group rule description: %q", v, errors)
		}
	}

	invalidDescriptions := []string{
		"`",
		"%%",
		`\`,
	}
	for _, v := range invalidDescriptions {
		_, errors := validSecurityGroupRuleDescription(v, "description")
		if len(errors) == 0 {
			t.Fatalf("%q should be an invalid security group rule description", v)
		}
	}
}

func TestValidAmazonSideASN(t *testing.T) {
	validAsns := []string{
		"7224",
		"9059",
		"10124",
		"17493",
		"64512",
		"64513",
		"65533",
		"65534",
		"4200000000",
		"4200000001",
		"4294967293",
		"4294967294",
	}
	for _, v := range validAsns {
		_, errors := validAmazonSideASN(v, "amazon_side_asn")
		if len(errors) != 0 {
			t.Fatalf("%q should be a valid ASN: %q", v, errors)
		}
	}

	invalidAsns := []string{
		"1",
		"ABCDEFG",
		"",
		"7225",
		"9058",
		"10125",
		"17492",
		"64511",
		"65535",
		"4199999999",
		"4294967295",
		"9999999999",
	}
	for _, v := range invalidAsns {
		_, errors := validAmazonSideASN(v, "amazon_side_asn")
		if len(errors) == 0 {
			t.Fatalf("%q should be an invalid ASN", v)
		}
	}
}

func TestValid4ByteASN(t *testing.T) {
	validAsns := []string{
		"0",
		"1",
		"65534",
		"65535",
		"4294967294",
		"4294967295",
	}
	for _, v := range validAsns {
		_, errors := valid4ByteASN(v, "bgp_asn")
		if len(errors) != 0 {
			t.Fatalf("%q should be a valid ASN: %q", v, errors)
		}
	}

	invalidAsns := []string{
		"-1",
		"ABCDEFG",
		"",
		"4294967296",
		"9999999999",
	}
	for _, v := range invalidAsns {
		_, errors := valid4ByteASN(v, "bgp_asn")
		if len(errors) == 0 {
			t.Fatalf("%q should be an invalid ASN", v)
		}
	}
}

func TestValidCustomerGatewayBGPASN(t *testing.T) {
	validAsns := []string{
		"1",
		"65000",
		"2147483647",
		"4200000000",
		"4294967294",
	}
	for _, v := range validAsns {
		_, errors := validCustomerGatewayBGPASN(v, "bgp_asn")
		if len(errors) != 0 {
			t.Fatalf("%q should be a valid ASN: %q", v, errors)
		}
	}

	invalidAsns := []string{
		"-1",
		"0",
		"ABCDEFG",
		"",
		"2147483648",
		"4199999999",
		"4294967295",
		"065000",
		"+65000",
	}
	for _, v := range invalidAsns {
		_, errors := validCustomerGatewayBGPASN(v, "bgp_asn")
		if len(errors) == 0 {
			t.Fatalf("%q should be an invalid ASN", v)
		}
	}
}

func TestValidateSecurityGroupRuleImportString(t *testing.T) {
	cases := map[string][]string{
		"sg-523AB9AC_INGRESS_TCP_80_80_sg-1A2B3C4D":  {"sg-523AB9AC", "ingress", "tcp", "80", "80", "sg-1A2B3C4D"},
		"sg-523AB9AC_egress_TCP_80_80_2001:DB8::/32": {"sg-523AB9AC", "egress", "tcp", "80", "80", "2001:db8::/32"},
		"sg-523AB9AC_ingress_47_0_0_SELF":            {"sg-523AB9AC", "ingress", "47", "0", "0", "self"},
	}

	for importStr, expected := range cases {
		parts, err := validateSecurityGroupRuleImportString(importStr)
		if err != nil {
			t.Fatalf("%q: unexpected error: %s", importStr, err)
		}
		if !reflect.DeepEqual(parts, expected) {
			t.Fatalf("%q: expected %q, got %q", importStr, expected, parts)
		}
	}

	invalid := []string{
		"SG-523AB9AC_ingress_tcp_80_80_10.0.0.0/8",
		"sg-523AB9AC_inbound_tcp_80_80_10.0.0.0/8",
		"sg-523AB9AC_ingress_gre_0_0_10.0.0.0/8",
	}
	for _, v := range invalid {
		if _, err := validateSecurityGroupRuleImportString(v); err == nil {
			t.Fatalf("%q should be an invalid import string", v)
		}
	}
}
