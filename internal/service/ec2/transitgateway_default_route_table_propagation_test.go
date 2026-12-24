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

func testAccTransitGatewayDefaultRouteTablePropagation_basic(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_propagation.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttrPair(resourceName, "original_default_route_table_id", transitGatewayResourceName, "propagation_default_route_table_id"),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_id", transitGatewayResourceName, "id"),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test.0", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_basic(1),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test.1", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_removed(),
				Check: testAccCheckTransitGatewayOptions(transitGatewayResourceName, func(options *ec2.TransitGatewayOptions) error {
					if aws.StringValue(options.PropagationDefaultRouteTableId) != aws.StringValue(options.AssociationDefaultRouteTableId) {
						return fmt.Errorf("default propagation route table %s is not restored", aws.StringValue(options.PropagationDefaultRouteTableId))
					}

					return nil
				}),
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTablePropagation_disappears(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_propagation.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName, &transitGateway),
					acctest.CheckResourceDisappears(acctest.Provider, tfec2.ResourceTransitGatewayDefaultRouteTablePropagation(), resourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTablePropagation_disappears_TransitGateway(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_propagation.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_basic(0),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName, &transitGateway),
					acctest.CheckResourceDisappears(acctest.Provider, tfec2.ResourceTransitGateway(), transitGatewayResourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccTransitGatewayDefaultRouteTablePropagation_disabled(t *testing.T) {
	var transitGateway ec2.TransitGateway
	resourceName := "aws_ec2_transit_gateway_default_route_table_propagation.test"
	transitGatewayResourceName := "aws_ec2_transit_gateway.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheckTransitGateway(t) },
		ErrorCheck:        acctest.ErrorCheck(t, ec2.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_disabled(true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName, &transitGateway),
					resource.TestCheckResourceAttr(resourceName, "original_default_route_table_id", ""),
					resource.TestCheckResourceAttrPair(resourceName, "transit_gateway_route_table_id", "aws_ec2_transit_gateway_route_table.test", "id"),
				),
			},
			{
				Config: testAccTransitGatewayDefaultRouteTablePropagationConfig_disabled(false),
				Check: testAccCheckTransitGatewayOptions(transitGatewayResourceName, func(options *ec2.TransitGatewayOptions) error {
					if v := aws.StringValue(options.DefaultRouteTablePropagation); v != ec2.DefaultRouteTablePropagationValueDisable {
						return fmt.Errorf("default route table propagation is %s, expected %s", v, ec2.DefaultRouteTablePropagationValueDisable)
					}

					return nil
				}),
			},
		},
	})
}

func testAccCheckTransitGatewayDefaultRouteTablePropagationExists(resourceName string, transitGateway *ec2.TransitGateway) resource.TestCheckFunc {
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

		if v, want := aws.StringValue(output.Options.PropagationDefaultRouteTableId), rs.Primary.Attributes["transit_gateway_route_table_id"]; v != want {
			return fmt.Errorf("EC2 Transit Gateway (%s) default propagation route table is %s, expected %s", rs.Primary.ID, v, want)
		}

		*transitGateway = *output

		return nil
	}
}

func testAccCheckTransitGatewayDefaultRouteTablePropagationDestroy(s *terraform.State) error {
	conn := acctest.Provider.Meta().(*conns.AWSClient).EC2Conn

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "aws_ec2_transit_gateway_default_route_table_propagation" {
			continue
		}

		output, err := tfec2.FindTransitGatewayByID(conn, rs.Primary.ID)

		if tfresource.NotFound(err) {
			continue
		}

		if err != nil {
			return err
		}

		if aws.StringValue(output.Options.PropagationDefaultRouteTableId) == rs.Primary.Attributes["original_default_route_table_id"] {
			continue
		}

		return fmt.Errorf("EC2 Transit Gateway Default Route Table Propagation %s still exists", rs.Primary.ID)
	}

	return nil
}

func testAccTransitGatewayDefaultRouteTablePropagationConfig_removed() string {
	return `
resource "aws_ec2_transit_gateway" "test" {}

resource "aws_ec2_transit_gateway_route_table" "test" {
  count = 2

  transit_gateway_id = aws_ec2_transit_gateway.test.id
}
`
}

func testAccTransitGatewayDefaultRouteTablePropagationConfig_basic(routeTableIndex int) string {
	return acctest.ConfigCompose(testAccTransitGatewayDefaultRouteTablePropagationConfig_removed(), fmt.Sprintf(`
resource "aws_ec2_transit_gateway_default_route_table_propagation" "test" {
  transit_gateway_id             = aws_ec2_transit_gateway.test.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.test[%[1]d].id
}
`, routeTableIndex))
}

func testAccTransitGatewayDefaultRouteTablePropagationConfig_disabled(withResource bool) string {
	config := `
resource "aws_ec2_transit_gateway" "test" {
  default_route_table_propagation = "disable"

  lifecycle {
    ignore_changes = [default_route_table_propagation]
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
resource "aws_ec2_transit_gateway_default_route_table_propagation" "test" {
  transit_gateway_id             = aws_ec2_transit_gateway.test.id
  transit_gateway_route_table_id = aws_ec2_transit_gateway_route_table.test.id
}
`)
}

func testAccCheckTransitGatewayOptions(resourceName string, check func(*ec2.TransitGatewayOptions) error) resource.TestCheckFunc {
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

		return check(output.Options)
	}
}
