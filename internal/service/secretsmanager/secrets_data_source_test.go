package secretsmanager_test

import (
	"fmt"
	"log"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/service/secretsmanager"
	sdkacctest "github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/acctest"
)

// func TestAccSecretsManagerSecretsDataSource_filter(t *testing.T) {
// 	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
// 	resourceName := "aws_secretsmanager_secret.test"
// 	dataSourceName := "data.aws_secretsmanager_secrets.test"
//
// 	propagationSleep := func() resource.TestCheckFunc {
// 		return func(s *terraform.State) error {
// 			log.Print("[DEBUG] Test: Sleep to allow secrets become visible in the list.")
// 			time.Sleep(30 * time.Second)
// 			return nil
// 		}
// 	}
//
// 	resource.ParallelTest(t, resource.TestCase{
// 		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheck(t) },
// 		ErrorCheck:        acctest.ErrorCheck(t, secretsmanager.EndpointsID),
// 		ProviderFactories: acctest.ProviderFactories,
// 		CheckDestroy:      testAccCheckSecretDestroy,
// 		Steps: []resource.TestStep{
// 			{
// 				Config: testAccConfigSecrets_filter(rName),
// 				Check:  propagationSleep(),
// 			},
// 			{
// 				Config: testAccConfigSecretsWithDataSource_filter(rName),
// 				Check: resource.ComposeTestCheckFunc(
// 					resource.TestCheckResourceAttr(dataSourceName, "arns.#", "1"),
// 					resource.TestCheckResourceAttr(dataSourceName, "names.#", "1"),
// 					resource.TestCheckResourceAttrPair(dataSourceName, "arns.0", resourceName, "arn"),
// 					resource.TestCheckResourceAttrPair(dataSourceName, "names.0", resourceName, "name"),
// 				),
// 			},
// 		},
// 	})
// }

func TestAccSecretsManagerSecretsDataSource_sortBy(t *testing.T) {
	rName := sdkacctest.RandomWithPrefix(acctest.ResourcePrefix)
	resourceName := "aws_secretsmanager_secret.test"
	dataSourceName := "data.aws_secretsmanager_secrets.test"

	propagationSleep := func() resource.TestCheckFunc {
		return func(s *terraform.State) error {
			log.Print("[DEBUG] Test: Sleep to allow secrets become visible in the list.")
			time.Sleep(30 * time.Second)
			return nil
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { acctest.PreCheck(t); testAccPreCheck(t) },
		ErrorCheck:        acctest.ErrorCheck(t, secretsmanager.EndpointsID),
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccCheckSecretDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccConfigSecrets_sortBy(rName),
				Check:  propagationSleep(),
			},
			{
				Config: testAccConfigSecretsWithDataSource_sortBy(rName, "created-date"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceName, "sort_by", "created-date"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "arns.*", resourceName, "arn"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "names.*", resourceName, "name"),
				),
			},
			{
				Config: testAccConfigSecretsWithDataSource_sortBy(rName, "last-accessed-date"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceName, "sort_by", "last-accessed-date"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "arns.*", resourceName, "arn"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "names.*", resourceName, "name"),
				),
			},
			{
				Config: testAccConfigSecretsWithDataSource_sortBy(rName, "last-changed-date"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceName, "sort_by", "last-changed-date"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "arns.*", resourceName, "arn"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "names.*", resourceName, "name"),
				),
			},
			{
				Config: testAccConfigSecretsWithDataSource_sortBy(rName, "name"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceName, "sort_by", "name"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "arns.*", resourceName, "arn"),
					resource.TestCheckTypeSetElemAttrPair(dataSourceName, "names.*", resourceName, "name"),
				),
			},
		},
	})
}

func testAccConfigSecrets_sortBy(rName string) string {
	return fmt.Sprintf(`
resource "aws_secretsmanager_secret" "test" {
  name = %[1]q
}
`, rName)
}

func testAccConfigSecretsWithDataSource_sortBy(rName, sortBy string) string {
	return acctest.ConfigCompose(
		testAccConfigSecrets_sortBy(rName),
		fmt.Sprintf(`
data "aws_secretsmanager_secrets" "test" {
  sort_by = %[1]q
}
`, sortBy))
}

// func testAccConfigSecrets_filter(rName string) string {
// 	return fmt.Sprintf(`
// resource "aws_secretsmanager_secret" "test" {
//   name = %[1]q
// }
// `, rName)
// }
//
// func testAccConfigSecretsWithDataSource_filter(rName string) string {
// 	return acctest.ConfigCompose(
// 		testAccConfigSecrets_filter(rName),
// 		`
// data "aws_secretsmanager_secrets" "test" {
//   filter {
//     name   = "name"
//     values = [aws_secretsmanager_secret.test.name]
//   }
// }
// `)
// }
