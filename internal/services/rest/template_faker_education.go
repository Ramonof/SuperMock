package rest

import (
	"strconv"

	"github.com/brianvoe/gofakeit/v7"
)

var (
	universityPrefix = fakerChoice("Westhaven", "Clearwater", "Ridgefield", "Oak Grove", "Silver Lake", "Ashbrook", "Brighton", "Maple Valley", "Fairview", "Northbridge", "Meadow Hill", "Redwood")
	universitySuffix = fakerChoice("College", "University", "Institute of Technology", "Polytechnic", "School of Arts", "State University")
	academicSubject  = fakerChoice("Accounting", "Architecture", "Astronomy", "Biochemistry", "Computer Science", "Economics", "Geology", "History", "Linguistics", "Mathematics", "Physics", "Sociology")
	coursePrefix     = fakerChoice("Introduction to", "Topics in", "Foundations of", "Advanced", "Research Methods in", "Studies in")
	campusName       = fakerChoice("Main", "Downtown", "West", "North", "South", "East", "Lakeside", "Riverside", "Hilltop", "City Centre")
	schoolType       = fakerChoice("High School", "Secondary School", "Academy", "Preparatory School")
)

func fakerUniversity() string { return universityPrefix() + " " + universitySuffix() }

var educationFakers = map[string]func() string{
	"University.name":              fakerUniversity,
	"University.prefix":            universityPrefix,
	"University.suffix":            universitySuffix,
	"Educator.university":          fakerUniversity,
	"Educator.course":              func() string { return coursePrefix() + " " + academicSubject() },
	"Educator.campus":              func() string { return campusName() + " Campus" },
	"Educator.secondarySchool":     func() string { return universityPrefix() + " " + schoolType() },
	"Educator.subjectWithNumber":   func() string { return academicSubject() + " " + strconv.Itoa(gofakeit.Number(100, 499)) },
	"IndustrySegments.industry":    fakerChoice("Technology", "Industrials", "Financials", "Real Estate", "Consumer Goods", "Energy", "Utilities", "Telecommunications", "Health Care", "Basic Materials"),
	"IndustrySegments.superSector": fakerChoice("Construction and Materials", "Industrial Goods and Services", "Banks", "Insurance", "Retail", "Food and Beverage", "Travel and Leisure", "Media", "Chemicals", "Transportation"),
	"IndustrySegments.sector":      fakerChoice("Industrial Metals", "Personal Goods", "Electronic Equipment", "Household Goods", "Food Producers", "Real Estate Investment Trusts", "Software and Computer Services", "Medical Equipment and Services"),
	"IndustrySegments.subSector":   fakerChoice("Application Software", "Computer Services", "Steel", "Specialty Chemicals", "Consumer Lending", "Life Insurance", "Airlines", "Hotels and Motels", "Railroads", "Footwear", "Renewable Electricity"),
}
