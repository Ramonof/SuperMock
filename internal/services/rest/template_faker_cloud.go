package rest

import (
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

func fakerHex(length int) string {
	const digits = "0123456789abcdef"
	result := make([]byte, length)
	for i := range result {
		result[i] = digits[gofakeit.Number(0, 15)]
	}
	return string(result)
}

func fakerAWSAccount() string {
	// The template provider uses ten digits, including a leading zero.
	return "0" + gofakeit.DigitN(9)
}

var fakerAWSRegion = fakerChoice("us-east-1", "us-west-2", "eu-west-1", "eu-central-1", "ap-southeast-1", "ap-northeast-1", "sa-east-1", "ca-central-1", "af-south-1")

func fakerAWSArn(service, resource string) string {
	return "arn:aws:" + service + ":" + fakerAWSRegion() + ":" + fakerAWSAccount() + ":" + resource
}

func fakerLoadBalancerArn(path string) func() string {
	return func() string {
		return fakerAWSArn("elasticloadbalancing", path+strings.ToLower(gofakeit.LetterN(8))+"/"+fakerHex(16))
	}
}

var cloudFakers = func() map[string]func() string {
	values := map[string]func() string{
		"Aws.region":            fakerAWSRegion,
		"Aws.accountId":         fakerAWSAccount,
		"Aws.acmARN":            func() string { return fakerAWSArn("acm", "certificate/"+gofakeit.UUID()) },
		"Aws.albARN":            fakerLoadBalancerArn("loadbalancer/app/"),
		"Aws.albTargetGroupARN": fakerLoadBalancerArn("targetgroup/"),
		"Aws.route53ZoneId":     func() string { return strings.ToUpper(gofakeit.LetterN(21)) },
		"Aws.subnetId":          func() string { return "subnet-" + fakerHex(17) },
		"Aws.vpcId":             func() string { return "vpc-" + fakerHex(17) },
		"Aws.securityGroupId":   func() string { return "sg-" + fakerHex(17) },
		"Azure.region":          fakerChoice("eastus", "westus2", "southcentralus", "northeurope", "westeurope", "uksouth", "centralindia", "australiaeast", "southeastasia"),
		"Azure.tenantId":        gofakeit.UUID,
		"Azure.subscriptionId":  gofakeit.UUID,
	}
	for field, prefix := range map[string]string{
		"firewall": "afw", "virtualWan": "vwan", "serviceBus": "sb", "keyVault": "kv",
		"resourceGroup": "rg", "managementGroup": "mg", "applicationGateway": "agw",
		"bastionHost": "bas", "loadBalancer": "lbi", "networkSecurityGroup": "nsg",
		"virtualNetwork": "vnet", "appServiceEnvironment": "ase", "appServicePlan": "asp",
		"loadTesting": "lt", "staticWebApp": "stapp", "virtualMachine": "vm",
		"storageAccount": "st", "containerRegistry": "cr", "containerApps": "ca",
		"containerAppsEnvironment": "cae", "containerInstance": "ci", "cosmosDBDatabase": "cosmos",
		"sqlDatabase": "sql", "mysqlDatabase": "mysql", "postgreSQLDatabase": "psql",
		"serviceBusQueue": "sbq", "serviceBusTopic": "sbt", "logAnalytics": "log",
	} {
		values["Azure."+field] = func() string { return prefix + "-" + fakerHex(16) }
	}
	return values
}()
