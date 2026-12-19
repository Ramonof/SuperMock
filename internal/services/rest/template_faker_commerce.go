package rest

import (
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var commerceFakers = map[string]func() string{
	"Job.position":                   gofakeit.JobTitle,
	"Job.field":                      fakerChoice("Accounting", "Arts", "Design", "Education", "Engineering", "IT", "Marketing", "Research", "Sales", "Support"),
	"Job.seniority":                  gofakeit.JobLevel,
	"Job.keySkills":                  fakerChoice("Project management", "Data analysis", "Technical writing", "Team leadership", "Negotiation", "Software development", "Quality assurance"),
	"Job.title":                      gofakeit.JobTitle,
	"Marketing.buzzwords":            gofakeit.BuzzWord,
	"Money.currency":                 gofakeit.CurrencyLong,
	"Money.currencyCode":             gofakeit.CurrencyShort,
	"Company.name":                   gofakeit.Company,
	"Company.bs":                     gofakeit.BS,
	"Company.suffix":                 gofakeit.CompanySuffix,
	"Company.url":                    func() string { return "https://" + gofakeit.DomainName() },
	"Company.industry":               fakerChoice("Agriculture", "Education", "Energy", "Food production", "Manufacturing", "Retail", "Software", "Telecommunications", "Transportation", "Publishing", "Construction", "Hospitality"),
	"Company.profession":             gofakeit.JobTitle,
	"Company.buzzword":               gofakeit.BuzzWord,
	"Company.logo":                   func() string { return "https://example.org/logos/" + gofakeit.UUID() + ".png" },
	"Company.catchPhrase":            gofakeit.Slogan,
	"Commerce.brand":                 gofakeit.Company,
	"Commerce.department":            gofakeit.ProductCategory,
	"Commerce.material":              gofakeit.ProductMaterial,
	"Commerce.vendor":                gofakeit.Company,
	"Commerce.price":                 func() string { return strconv.FormatFloat(gofakeit.Price(0.01, 1000), 'f', 2, 64) },
	"Commerce.productName":           gofakeit.ProductName,
	"Commerce.promotionCode":         func() string { return strings.ToUpper(gofakeit.LetterN(6)) + gofakeit.DigitN(4) },
	"Subscription.plans":             fakerChoice("Free", "Basic", "Starter", "Professional", "Business", "Enterprise"),
	"Subscription.statuses":          fakerChoice("Active", "Pending", "Idle", "Cancelled", "Trial", "Expired"),
	"Subscription.paymentMethods":    fakerChoice("Credit card", "Bank transfer", "Debit card", "PayPal", "Cash"),
	"Subscription.subscriptionTerms": fakerChoice("Monthly", "Quarterly", "Annual", "Biennial"),
	"Subscription.paymentTerms":      fakerChoice("Due on receipt", "Net 7", "Net 15", "Net 30", "Net 60", "Net 90"),
	"Color.name":                     gofakeit.Color,
	"Color.hex":                      gofakeit.HexColor,
	"Size.adjective":                 fakerChoice("Tiny", "Small", "Medium", "Large", "Extra large", "Oversized"),
	"GarmentSize.size":               fakerChoice("XS", "S", "M", "L", "XL", "XXL", "XXXL"),
}
