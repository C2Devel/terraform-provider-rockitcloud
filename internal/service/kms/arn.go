package kms

import (
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go/aws/arn"
)

const (
	ARNSeparator = "/"
	ARNService   = "kms"

	keyARNResourcePrefix = "key" + ARNSeparator
)

// KeyARN returns the ARN of the KMS key with the specified ID.
// The Rockit Cloud KMS API does not return key ARNs, so they are composed locally
// from the provider configuration and the key ID returned by the API.
func KeyARN(partition, region, accountID, keyID string) string {
	return arn.ARN{
		Partition: partition,
		Service:   ARNService,
		Region:    region,
		AccountID: accountID,
		Resource:  keyARNResourcePrefix + keyID,
	}.String()
}

// AliasARN returns the ARN of the KMS alias with the specified name.
// The Rockit Cloud KMS API does not return alias ARNs, so they are composed locally
// from the provider configuration and the alias name returned by the API.
func AliasARN(partition, region, accountID, aliasName string) string {
	return arn.ARN{
		Partition: partition,
		Service:   ARNService,
		Region:    region,
		AccountID: accountID,
		Resource:  aliasName,
	}.String()
}

// KeyIDFromARNOrAliasName converts the specified key or alias ARN to the identifier accepted by the KMS API.
// Key IDs and alias names are returned unchanged because the API accepts only them.
// See https://docs.aws.amazon.com/kms/latest/APIReference/API_DescribeKey.html#API_DescribeKey_RequestParameters.
func KeyIDFromARNOrAliasName(idOrARN string) string {
	if !arn.IsARN(idOrARN) {
		return idOrARN
	}

	parsedARN, err := arn.Parse(idOrARN)

	if err != nil {
		return idOrARN
	}

	return strings.TrimPrefix(parsedARN.Resource, keyARNResourcePrefix)
}

// AliasNameFromARNOrName converts the specified alias ARN to the alias name accepted by the KMS API.
// Alias names are returned unchanged because the API accepts only them.
func AliasNameFromARNOrName(nameOrARN string) string {
	if !arn.IsARN(nameOrARN) {
		return nameOrARN
	}

	parsedARN, err := arn.Parse(nameOrARN)

	if err != nil {
		return nameOrARN
	}

	return parsedARN.Resource
}

// AliasARNToKeyARN converts an alias ARN to a CMK ARN.
func AliasARNToKeyARN(inputARN, keyID string) (string, error) {
	parsedARN, err := arn.Parse(inputARN)

	if err != nil {
		return "", fmt.Errorf("error parsing ARN (%s): %w", inputARN, err)
	}

	if actual, expected := parsedARN.Service, ARNService; actual != expected {
		return "", fmt.Errorf("expected service %s in ARN (%s), got: %s", expected, inputARN, actual)
	}

	outputARN := arn.ARN{
		Partition: parsedARN.Partition,
		Service:   parsedARN.Service,
		Region:    parsedARN.Region,
		AccountID: parsedARN.AccountID,
		Resource:  strings.Join([]string{"key", keyID}, ARNSeparator),
	}.String()

	return outputARN, nil
}

// KeyARNOrIDEqual returns whether two CMK ARNs or IDs are equal.
func KeyARNOrIDEqual(arnOrID1, arnOrID2 string) bool {
	if arnOrID1 == arnOrID2 {
		return true
	}

	// Key ARN: arn:aws:kms:us-east-2:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab
	// Key ID: 1234abcd-12ab-34cd-56ef-1234567890ab
	arn1, err := arn.Parse(arnOrID1)
	firstIsARN := err == nil
	arn2, err := arn.Parse(arnOrID2)
	secondIsARN := err == nil

	if firstIsARN && !secondIsARN {
		return arn1.Resource == keyARNResourcePrefix+arnOrID2
	}

	if secondIsARN && !firstIsARN {
		return arn2.Resource == keyARNResourcePrefix+arnOrID1
	}

	return false
}
