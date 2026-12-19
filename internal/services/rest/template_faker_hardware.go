package rest

import (
	"fmt"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var hardwareFakers = map[string]func() string{
	"Device.platform":                        fakerChoice("Android", "iOS", "Windows", "macOS", "Linux", "ChromeOS"),
	"Device.modelName":                       fakerChoice("Pixel 8", "iPhone 14", "Galaxy S23", "ThinkPad T14", "Surface Pro 9", "MacBook Air", "XPS 13"),
	"Device.manufacturer":                    fakerChoice("Apple", "Samsung", "Google", "Dell", "Lenovo", "Microsoft", "Asus", "Sony"),
	"Device.serial":                          func() string { return strings.ToUpper(gofakeit.LetterN(3)) + gofakeit.DigitN(9) },
	"ElectricalComponents.active":            fakerChoice("transistor", "diode", "thyristor", "operational amplifier", "microcontroller", "voltage regulator"),
	"ElectricalComponents.passive":           fakerChoice("capacitor", "resistor", "inductor", "transformer", "potentiometer", "thermistor"),
	"ElectricalComponents.electromechanical": fakerChoice("relay", "solenoid", "rotary switch", "stepper motor", "contactor", "circuit breaker"),
	"House.room":                             fakerChoice("living room", "kitchen", "bedroom", "bathroom", "office", "dining room", "laundry room", "pantry", "attic", "basement"),
	"House.furniture":                        fakerChoice("desk", "sofa", "bookshelf", "wardrobe", "nightstand", "armchair", "dining table", "coffee table", "chest of drawers"),
	"Appliance.brand":                        fakerChoice("Bosch", "Miele", "Whirlpool", "Electrolux", "Samsung", "Haier", "LG", "Siemens"),
	"Appliance.equipment":                    fakerChoice("dishwasher", "washing machine", "refrigerator", "oven", "microwave", "dryer", "vacuum cleaner", "freezer"),
	"Construction.materials":                 fakerChoice("concrete", "rebar", "brick", "drywall", "timber", "plywood", "gravel", "limestone", "structural steel"),
	"Construction.roles":                     fakerChoice("site supervisor", "project manager", "foreman", "estimator", "architect", "safety officer", "quantity surveyor"),
	"Construction.trades":                    fakerChoice("carpentry", "masonry", "plumbing", "roofing", "glazing", "painting", "welding", "tiling"),
	"Construction.heavyEquipment":            fakerChoice("excavator", "tower crane", "bulldozer", "backhoe loader", "road roller", "grader", "dump truck"),
	"Construction.subcontractCategories":     fakerChoice("site preparation", "mechanical systems", "interior finishes", "electrical installation", "landscaping", "structural framing"),
	// Synthetic estimating codes, independent of any particular contractor's catalog.
	"Construction.standardCostCodes": func() string { return fmt.Sprintf("%02d-%03d", gofakeit.Number(1, 16), gofakeit.Number(1, 999)) },
}
