package ec2_test

import (
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/ec2"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/acctest"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	tfec2 "github.com/hashicorp/terraform-provider-aws/internal/service/ec2"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

func testAccTransitGatewayDefaultRouteTableAssociation_basic(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_association.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttrPair(resourceName, "original_default_route_table_id", transitGatewayResourceName, "association_default_route_table_id"),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_id", transitGatewayResourceName, "id"),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test.0", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(1),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test.1", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_removed(),
				Check: testAccCheckTransitGatewayOptions(transitGatewayResourceName, func(options *ec2.TransitGatewayOptions) error {
					if aws.StringValue(options.AssociationDefaultRouteTableId) != aws.StringValue(options.PropagationDefaultRouteTableId) {
						return fmt.Errorf("default association route table %s is not restored", aws.StringValue(options.AssociationDefaultRouteTableId))
					}

					return nil
				}),
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTableAssociation_disappears(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_association.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					acctest.CheckResourceDisappears(acctest.Provider, tfec2.ResourceTransitGatewayDefaultRouteTableAssociation(), resourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTableAssociation_disappears_TransitGateway(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_association.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					acctest.CheckResourceDisappears(acctest.Provider, tfec2.ResourceTransitGateway(), transitGatewayResourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTableAssociation_disabled(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_association.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_disabled(true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttr(resourceName, "original_default_route_table_id", ""),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_disabled(false),
				Check: testAccCheckTransitGatewayOptions(transitGatewayResourceName, func(options *ec2.TransitGatewayOptions) error {
					if v := aws.StringValue(options.DefaultRouteTableAssociation); v != ec2.DefaultRouteTableAssociationValueDisable {
						return fmt.Errorf("default route table association is %s, expected %s", v, ec2.DefaultRouteTableAssociationValueDisable)
					}

					return nil
				}),
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTableAssociation_originalRouteTableDeleted(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_association.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy,
			testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTableAssociationConfig_originalRouteTableDeleted(),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName, &transitGateway),
					testAccCheckTransitGatewayRouteTableDisappearsByAttribute(resourceName, "original_default_route_table_id"),
				),
			},
		},
	})
}

func testAccCheckTransitGatewayDefaultRouteTableAssociationExists(resourceName string, transitGateway *ec2.TransitGateway) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("Not found: %s", resourceName)
		}

		conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

		output, err := tfec2.FindTransitGatewayByID(conn, rs.Primary.ID)

		if err != nil {
			return err
		}

		if v, want := aws.StringValue(output.Options.AssociationDefaultRouteTableId), rs.Primary.Attributes["transit_gateway_route_table_id"]; v != want {
			return fmt.Errorf("EC2 Transit Gateway (%s) default association route table is %s, expected %s", rs.Primary.ID, v, want)
		}

		*transitGateway = *output

		return nil
	}
}

func testAccCheckTransitGatewayDefaultRouteTableAssociationDestroy(s *terraform.State) error {
	conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "aws_ec2_transit_gateway_default_route_table_association" {
			continue
		}

		output, err := tfec2.FindTransitGatewayByID(conn, rs.Primary.ID)

		if tfresource.NotFound(err) {
			continue
		}

		if err != nil {
			return err
		}

		if aws.StringValue(output.Options.AssociationDefaultRouteTableId) == rs.Primary.Attributes["original_default_route_table_id"] {
			continue
		}

		return fmt.Errorf("EC2 Transit Gateway Default Route Table Association %s still exists", rs.Primary.ID)
	}

	return nil
}

func testAccTransitGatewayDefaultRouteTableAssociationConfig_removed() string {
	return `
resource "aws_ec2_transit_gateway" "test" {}

resource "aws_ec2_transit_gateway_route_table" "test" {
  count = 2

  transit_gateway_id = aws_ec2_transit_gateway.test.id
}
`
}

func testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(routeTableIndex int) string {
	return acctest.ConfigCompose(testAccTransitGatewayDefaultRouteTableAssociationConfig_removed(), fmt.Sprintf(`
resource "aws_ec2_transit_gateway_default_route_table_association" "test" {
  transit_gateway_id             = aws_ec2_transit_gateway.test.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.test[%[1]d].id
}
`, routeTableIndex))
}

func testAccTransitGatewayDefaultRouteTableAssociationConfig_disabled(withResource bool) string {
	config := `
resource "aws_ec2_transit_gateway" "test" {
  default_route_table_association = "disable"

  lifecycle {
    ignore_changes = [default_route_table_association]
  }
}

resource "aws_ec2_transit_gateway_route_table" "test" {
  transit_gateway_id = aws_ec2_transit_gateway.test.id
}
`

	if !withResource {
		return config
	}

	return acctest.ConfigCompose(config, `
resource "aws_ec2_transit_gateway_default_route_table_association" "test" {
  transit_gateway_id             = aws_ec2_transit_gateway.test.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.test.id
}
`)
}

// Original route table stays default for neither association nor propagation, so it can be deleted
func testAccTransitGatewayDefaultRouteTableAssociationConfig_originalRouteTableDeleted() string {
	return acctest.ConfigCompose(testAccTransitGatewayDefaultRouteTableAssociationConfig_basic(0), `
resource "aws_ec2_transit_gateway_default_route_table_propagation" "test" {
  transit_gateway_id             = aws_ec2_transit_gateway.test.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.test[0].id
}
`)
}
