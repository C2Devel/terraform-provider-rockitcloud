package paas

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// The cloud does not manage Kafka ACLs, so aws_paas_kafka_acl uses the Kafka Admin API of the
// service on behalf of its super user (the ACL administrator). By default, the connection
// settings are taken from the service: the SASL_SSL endpoint, super_user, the password of
// super_user (DescribeUser returns it in plain text), the SASL mechanism and the CA certificate
// of K2 Cloud PaaS for the region. The connection block of the resource overrides them.

// kafkaPaaSCACertificates contains the CA certificates of K2 Cloud PaaS, which issues
// the certificates of the TLS listeners of PaaS services:
// https://docs.k2.cloud/en/services/paas/index.html#paastlscertificate
var kafkaPaaSCACertificates = map[string]string{
	"ru-msk": `-----BEGIN CERTIFICATE-----
MIIDLTCCAhWgAwIBAgIQUdPikuGMVDRJnygFbWPBXDANBgkqhkiG9w0BAQsFADAg
MR4wHAYDVQQDDBVLMiBDbG91ZCBQYWFTIFJvb3QgQ0EwHhcNMjYxMTI2MTI1OTE4
WhcNMzYxMTI0MTI1OTE4WjAgMR4wHAYDVQQDDBVLMiBDbG91ZCBQYWFTIFJvb3Qg
Q0EwggEiMA0GCSqGSIb3DQEBAQUAA4IBDwAwggEKAoIBAQDNsyQoeZ+IdlQEjWuV
VFtoJ/0JjSqNVM/3xwyJYQQci7CZRzoPX5gSKL0PWPtCeQ/zyWeClumORP8sdDIy
7dQff/ostTUK9B3fnhq9VVpXR4a+SpYm/9xZrNRQ8lkJFVNaTTbxNvHD3MCZGDrb
S00YORH3lk0Dh05YNz8ZfO2JFmh/di1ZrIBeuKm1a3f1D59kYMXCIGCP5zwDcd9B
AqpqzM48Z1hmdH6jDPXNIlCqx/MYJZ+zLkN3zE+54fcFg4Fo1e40cGD+o7RjoyYj
QGnep3jEerjeGoFCh51lDkSigpvvkDENKxQFWIQ/+RQbpPKEYAyV9YI2BG9lJ5cx
FW2rAgMBAAGjYzBhMA8GA1UdEwEB/wQFMAMBAf8wDgYDVR0PAQH/BAQDAgEGMB0G
A1UdDgQWBBQHQPgEZGx1j8h3Oi03ajnO9BX7UzAfBgNVHSMEGDAWgBQHQPgEZGx1
j8h3Oi03ajnO9BX7UzANBgkqhkiG9w0BAQsFAAOCAQEAy6rtR80cuRdRN1ZRNvFB
S2aBlND9cXIlYIsHvv8QtqKRrozjAmMrxiMwE0URg0Vb/q76ci76dW080QTd0s8Y
iJ2BI2ojiwMDR++zOOpsm/sw+ZC7DMWV+kEU53BWKRqUBmiFkiADisXK+8meMzrL
i00j9uu/hvuuoaFgGwHKw95DbIXZjfHUCG/gaivr+GUVW/JdwCR3dPWbBoi1ZSER
HWND/6+e/ywH95lwmVXN/taPf4XuMDhe8jOYO/TlAjSNgAq9gYWcr7ivZClCi5V5
QhgRvD/+Q5RicIXFO/np0nuvQOezg5gsJaAMQ2MCu919W3CdCmxd+pSGjXM+DYzs
nQ==
-----END CERTIFICATE-----
`,
}

const (
	kafkaSASLSSLEndpointName = "SASL_SSL"
	kafkaAdminTimeout        = 30 * time.Second

	kafkaSASLMechanismScramSha256 = "SCRAM-SHA-256"
	kafkaSASLMechanismScramSha512 = "SCRAM-SHA-512"
)

// kafkaAdminDialContext opens TCP connections to the brokers. Tests replace it to reach brokers
// through port forwarding; the TLS server name is still the broker address.
var kafkaAdminDialContext = (&net.Dialer{Timeout: kafkaAdminTimeout}).DialContext

type kafkaAdminConnection struct {
	BootstrapServers []string
	TLS              bool
	CACertificate    string
	SASLMechanism    string
	Username         string
	Password         string
}

// kafkaAdminConnections caches the connection settings resolved from the service, so that
// many ACLs of one service do not read the service and its super user for each ACL.
var kafkaAdminConnections sync.Map

func kafkaAdminConnectionSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeList,
		Optional: true,
		MaxItems: 1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"bootstrap_servers": {
					Type:     schema.TypeList,
					Optional: true,
					Elem:     &schema.Schema{Type: schema.TypeString},
				},
				"ca_cert": {
					Type:     schema.TypeString,
					Optional: true,
				},
				"password": {
					Type:         schema.TypeString,
					Optional:     true,
					Sensitive:    true,
					RequiredWith: []string{"kafka_connection.0.username"},
				},
				"tls": {
					Type:     schema.TypeBool,
					Optional: true,
					Default:  true,
				},
				"username": {
					Type:         schema.TypeString,
					Optional:     true,
					RequiredWith: []string{"kafka_connection.0.password"},
				},
			},
		},
	}
}

// resolveKafkaAdminConnection returns the settings to connect to the Kafka Admin API of the service.
func resolveKafkaAdminConnection(ctx context.Context, conn *paas.PaaS, region, serviceID string, override map[string]interface{}) (*kafkaAdminConnection, error) {
	var defaults *kafkaAdminConnection

	if v, ok := kafkaAdminConnections.Load(serviceID); ok {
		defaults = v.(*kafkaAdminConnection)
	} else {
		resolved, err := readKafkaAdminConnection(ctx, conn, region, serviceID, override)
		if err != nil {
			return nil, err
		}
		defaults = resolved
		// Settings partially taken from the override are not cached.
		if len(override) == 0 {
			kafkaAdminConnections.Store(serviceID, defaults)
		}
	}

	connection := *defaults

	if v, ok := override["bootstrap_servers"].([]interface{}); ok && len(v) > 0 {
		connection.BootstrapServers = nil
		for _, server := range v {
			if s, ok := server.(string); ok && s != "" {
				connection.BootstrapServers = append(connection.BootstrapServers, s)
			}
		}
	}
	if v, ok := override["tls"].(bool); ok {
		connection.TLS = v
	}
	if v, ok := override["ca_cert"].(string); ok && v != "" {
		connection.CACertificate = v
	}
	if v, ok := override["username"].(string); ok && v != "" {
		connection.Username = v
		connection.Password, _ = override["password"].(string)
	}

	if len(connection.BootstrapServers) == 0 {
		return nil, fmt.Errorf("PaaS Service (%s) has no %s endpoint: enable tls, external and sasl in the kafka block, "+
			"or set kafka_connection.bootstrap_servers", serviceID, kafkaSASLSSLEndpointName)
	}
	if connection.Username == "" || connection.Password == "" {
		return nil, fmt.Errorf("PaaS Service (%s) has no super_user: set authz and super_user in the kafka block, "+
			"or set kafka_connection.username and kafka_connection.password", serviceID)
	}
	if connection.TLS && connection.CACertificate == "" {
		return nil, fmt.Errorf("no CA certificate of K2 Cloud PaaS is known for region %q: set kafka_connection.ca_cert", region)
	}

	return &connection, nil
}

// readKafkaAdminConnection reads the default connection settings from the service. Settings that
// are overridden are not read, so that, for example, the super user password is not required
// when kafka_connection.username is set.
func readKafkaAdminConnection(ctx context.Context, conn *paas.PaaS, region, serviceID string, override map[string]interface{}) (*kafkaAdminConnection, error) {
	service, err := findServiceByID(ctx, conn, serviceID)

	if err != nil {
		return nil, fmt.Errorf("reading PaaS Service (%s): %w", serviceID, err)
	}

	if serviceType := aws.StringValue(service.ServiceType); serviceType != services.ServiceTypeKafka {
		return nil, fmt.Errorf("PaaS Service (%s) has type %q, Kafka ACLs are supported only for %q services",
			serviceID, serviceType, services.ServiceTypeKafka)
	}

	connection := &kafkaAdminConnection{
		TLS:           true,
		CACertificate: kafkaPaaSCACertificates[region],
		SASLMechanism: kafkaSASLMechanismScramSha512,
	}

	for _, endpoint := range service.Endpoints {
		if endpoint != nil && strings.Contains(aws.StringValue(endpoint.Name), kafkaSASLSSLEndpointName) {
			connection.BootstrapServers = aws.StringValueSlice(endpoint.Addresses)
			break
		}
	}

	if v, ok := service.Parameters["saslMechanism"].(string); ok && v != "" {
		connection.SASLMechanism = v
	}

	if v, _ := override["username"].(string); v != "" {
		return connection, nil
	}

	superUser, _ := service.Parameters["superUser"].(string)
	if superUser == "" {
		return connection, nil
	}

	user, err := findKafkaUserByName(ctx, conn, serviceID, superUser)

	if tfresource.NotFound(err) {
		return nil, fmt.Errorf("PaaS Service (%s) super user %s not found", serviceID, superUser)
	}

	if err != nil {
		return nil, fmt.Errorf("reading Kafka super user (%s): %w", superUser, err)
	}

	connection.Username = superUser
	connection.Password, _ = user.Parameters["password"].(string)

	return connection, nil
}

// newKafkaAdminClient creates a Kafka Admin API client. The caller closes it.
func newKafkaAdminClient(connection *kafkaAdminConnection) (*kadm.Client, error) {
	var mechanism scram.Auth
	mechanism.User = connection.Username
	mechanism.Pass = connection.Password

	opts := []kgo.Opt{
		kgo.SeedBrokers(connection.BootstrapServers...),
		kgo.DialTimeout(kafkaAdminTimeout),
		kgo.RequestRetries(3),
	}

	switch connection.SASLMechanism {
	case kafkaSASLMechanismScramSha512:
		opts = append(opts, kgo.SASL(mechanism.AsSha512Mechanism()))
	case kafkaSASLMechanismScramSha256:
		opts = append(opts, kgo.SASL(mechanism.AsSha256Mechanism()))
	default:
		return nil, fmt.Errorf("unsupported Kafka SASL mechanism %q", connection.SASLMechanism)
	}

	var tlsConfig *tls.Config
	if connection.TLS {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(connection.CACertificate)) {
			return nil, fmt.Errorf("parsing the CA certificate: no PEM certificates found")
		}
		tlsConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}

	// TLS is set up in the dialer, so that the server name is always the broker address
	// even when kafkaAdminDialContext connects through another address.
	opts = append(opts, kgo.Dialer(func(ctx context.Context, network, address string) (net.Conn, error) {
		rawConn, err := kafkaAdminDialContext(ctx, network, address)
		if err != nil || tlsConfig == nil {
			return rawConn, err
		}

		host, _, err := net.SplitHostPort(address)
		if err != nil {
			rawConn.Close()
			return nil, err
		}

		config := tlsConfig.Clone()
		config.ServerName = host
		tlsConn := tls.Client(rawConn, config)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			rawConn.Close()
			return nil, err
		}

		return tlsConn, nil
	}))

	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}

	return kadm.NewClient(client), nil
}
