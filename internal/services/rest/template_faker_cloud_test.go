package rest

import (
	"regexp"
	"testing"
)

func TestCloudFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, cloudFakers, map[string]string{
		"Aws":   "region accountId acmARN albARN subnetId vpcId albTargetGroupARN route53ZoneId securityGroupId",
		"Azure": "region tenantId firewall virtualWan serviceBus keyVault subscriptionId resourceGroup managementGroup applicationGateway bastionHost loadBalancer networkSecurityGroup virtualNetwork appServiceEnvironment appServicePlan loadTesting staticWebApp virtualMachine storageAccount containerRegistry containerApps containerAppsEnvironment containerInstance cosmosDBDatabase sqlDatabase mysqlDatabase postgreSQLDatabase serviceBusQueue serviceBusTopic logAnalytics",
	})
}

func TestCloudFakerFormats(t *testing.T) {
	const uuid = "[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}"
	const region = "[a-z]{2}-[a-z]+-[0-9]"
	const elb = "arn:aws:elasticloadbalancing:" + region + ":0[0-9]{9}:"
	for key, pattern := range map[string]string{
		"Aws.accountId":         "0[0-9]{9}",
		"Aws.route53ZoneId":     "[A-Z]{21}",
		"Aws.acmARN":            "arn:aws:acm:" + region + ":0[0-9]{9}:certificate/" + uuid,
		"Aws.albARN":            elb + "loadbalancer/app/[a-z]+/[0-9a-f]{16}",
		"Aws.albTargetGroupARN": elb + "targetgroup/[a-z]+/[0-9a-f]{16}",
		"Aws.securityGroupId":   "sg-[0-9a-f]{17}",
		"Aws.vpcId":             "vpc-[0-9a-f]{17}",
		"Aws.subnetId":          "subnet-[0-9a-f]{17}",
		"Azure.region":          "[a-z]+[0-9]?",
		"Azure.subscriptionId":  uuid, "Azure.tenantId": uuid,
		"Azure.resourceGroup":            "rg-[0-9a-f]{16}",
		"Azure.postgreSQLDatabase":       "psql-[0-9a-f]{16}",
		"Azure.containerAppsEnvironment": "cae-[0-9a-f]{16}",
	} {
		re := regexp.MustCompile("^" + pattern + "$")
		for range 50 {
			if got := templateFakers[key](); !re.MatchString(got) {
				t.Fatalf("%s generated %q", key, got)
			}
		}
	}
}
