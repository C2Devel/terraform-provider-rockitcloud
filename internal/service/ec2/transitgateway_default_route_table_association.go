package ec2

import (
	"fmt"
	"log"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/ec2"
	"github.com/hashicorp/aws-sdk-go-base/v2/awsv1shim/v2/tfawserr"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

func ResourceTransitGatewayDefaultRouteTableAssociation() *schema.Resource {
	return &schema.Resource{
		Create: resourceTransitGatewayDefaultRouteTableAssociationCreate,
		Read:   resourceTransitGatewayDefaultRouteTableAssociationRead,
		Update: resourceTransitGatewayDefaultRouteTableAssociationUpdate,
		Delete: resourceTransitGatewayDefaultRouteTableAssociationDelete,

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			"original_default_route_table_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"transit_gateway_id": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.NoZeroValues,
			},
			"transit_gateway_route_table_id": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validation.NoZeroValues,
			},
		},
	}
}

func resourceTransitGatewayDefaultRouteTableAssociationCreate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).EC2Conn

	transitGatewayID := d.Get("transit_gateway_id").(string)
	transitGateway, err := FindTransitGatewayByID(conn, transitGatewayID)

	if err != nil {
		return fmt.Errorf("error reading EC2 Transit Gateway (%s): %w", transitGatewayID, err)
	}

	routeTableID := d.Get("transit_gateway_route_table_id").(string)
	timeout := d.Timeout(schema.TimeoutCreate)
	err = modifyTransitGatewayDefaultRouteTableAssociation(conn, transitGatewayID, routeTableID, timeout)

	if err != nil {
		return fmt.Errorf("error creating EC2 Transit Gateway Default Route Table Association (%s): %w", transitGatewayID, err)
	}

	d.SetId(transitGatewayID)
	d.Set("original_default_route_table_id", transitGateway.Options.AssociationDefaultRouteTableId)

	return resourceTransitGatewayDefaultRouteTableAssociationRead(d, meta)
}

func resourceTransitGatewayDefaultRouteTableAssociationRead(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).EC2Conn

	transitGateway, err := FindTransitGatewayByID(conn, d.Id())

	if !d.IsNewResource() && tfresource.NotFound(err) {
		log.Printf("[WARN] EC2 Transit Gateway (%s) not found, removing Default Route Table Association from state", d.Id())
		d.SetId("")
		return nil
	}

	if err != nil {
		return fmt.Errorf("error reading EC2 Transit Gateway Default Route Table Association (%s): %w", d.Id(), err)
	}

	d.Set("transit_gateway_id", transitGateway.TransitGatewayId)
	d.Set("transit_gateway_route_table_id", transitGateway.Options.AssociationDefaultRouteTableId)

	return nil
}

func resourceTransitGatewayDefaultRouteTableAssociationUpdate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).EC2Conn

	routeTableID := d.Get("transit_gateway_route_table_id").(string)
	timeout := d.Timeout(schema.TimeoutUpdate)

	if err := modifyTransitGatewayDefaultRouteTableAssociation(conn, d.Id(), routeTableID, timeout); err != nil {
		return fmt.Errorf("error updating EC2 Transit Gateway Default Route Table Association (%s): %w", d.Id(), err)
	}

	return resourceTransitGatewayDefaultRouteTableAssociationRead(d, meta)
}

func resourceTransitGatewayDefaultRouteTableAssociationDelete(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*conns.AWSClient).EC2Conn

	originalRouteTableID := d.Get("original_default_route_table_id").(string)
	timeout := d.Timeout(schema.TimeoutDelete)

	log.Printf("[DEBUG] Deleting EC2 Transit Gateway Default Route Table Association: %s", d.Id())
	err := modifyTransitGatewayDefaultRouteTableAssociation(conn, d.Id(), originalRouteTableID, timeout)

	// Platform checks route table before transit gateway: original table or whole transit gateway is gone
	if tfawserr.ErrCodeEquals(err, ErrCodeInvalidRouteTableIDNotFound) {
		_, err = FindTransitGatewayByID(conn, d.Id())

		if tfresource.NotFound(err) {
			return nil
		}

		if err == nil {
			err = modifyTransitGatewayDefaultRouteTableAssociation(conn, d.Id(), "", timeout)
		}
	}

	if tfawserr.ErrCodeEquals(err, ErrCodeIncorrectState, ErrCodeInvalidTransitGatewayIDNotFound) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("error deleting EC2 Transit Gateway Default Route Table Association (%s): %w", d.Id(), err)
	}

	return nil
}

// Empty route table ID disables default association.
// Platform rejects route table ID while default association is disabled, so state is sent together with ID.
func modifyTransitGatewayDefaultRouteTableAssociation(
	conn *ec2.EC2, transitGatewayID, routeTableID string, timeout time.Duration,
) error {
	options := &ec2.ModifyTransitGatewayOptions{
		DefaultRouteTableAssociation: aws.String(ec2.DefaultRouteTableAssociationValueDisable),
	}

	if routeTableID != "" {
		options.DefaultRouteTableAssociation = aws.String(ec2.DefaultRouteTableAssociationValueEnable)
		options.AssociationDefaultRouteTableId = aws.String(routeTableID)
	}

	input := &ec2.ModifyTransitGatewayInput{
		Options:          options,
		TransitGatewayId: aws.String(transitGatewayID),
	}

	if _, err := conn.ModifyTransitGateway(input); err != nil {
		return err
	}

	if _, err := WaitTransitGatewayUpdated(conn, transitGatewayID, timeout); err != nil {
		return fmt.Errorf("waiting for update: %w", err)
	}

	return nil
}
