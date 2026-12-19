package rest

import (
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

// Keep the genus and specific epithet paired when producing a full name.
var animalNames = []string{
	"Panthera leo", "Panthera tigris", "Canis lupus", "Vulpes vulpes",
	"Felis catus", "Ailuropoda melanoleuca", "Ursus arctos", "Lutra lutra",
	"Orcinus orca", "Tursiops truncatus", "Aquila chrysaetos", "Falco peregrinus",
	"Strix aluco", "Corvus corax", "Bubo bubo", "Octopus vulgaris",
	"Chelonia mydas", "Apis mellifera", "Gorilla gorilla", "Lynx lynx",
}

func animalGenus() string {
	genus, _, _ := strings.Cut(gofakeit.RandomString(animalNames), " ")
	return genus
}

func animalSpecies() string {
	_, species, _ := strings.Cut(gofakeit.RandomString(animalNames), " ")
	return species
}

var natureFakers = map[string]func() string{
	"Animal.name":               gofakeit.Animal,
	"Animal.genus":              animalGenus,
	"Animal.species":            animalSpecies,
	"Animal.scientificName":     fakerChoice(animalNames...),
	"Cat.name":                  gofakeit.PetName,
	"Cat.breed":                 gofakeit.Cat,
	"Cat.registry":              fakerChoice("CFA", "TICA", "GCCF", "FIFe", "WCF", "ACFA"),
	"Horse.name":                fakerChoice("Breeze", "Copper", "Willow", "Luna", "Scout", "Dancer", "Maple", "Jasper", "Thunder", "Pepper", "Cedar", "Misty"),
	"Horse.breed":               fakerChoice("Arabian", "Thoroughbred", "Andalusian", "Percheron", "Morgan", "Clydesdale", "Appaloosa", "Friesian", "Hanoverian", "Shetland Pony"),
	"Science.element":           fakerChoice("Hydrogen", "Helium", "Carbon", "Oxygen", "Nitrogen", "Neon", "Silicon", "Sulfur", "Iron", "Copper", "Gold", "Silver", "Titanium", "Zinc", "Calcium"),
	"Science.elementSymbol":     fakerChoice("H", "He", "C", "O", "N", "Ne", "Si", "S", "Fe", "Cu", "Au", "Ag", "Ti", "Zn", "Ca"),
	"Science.unit":              fakerChoice("metre", "kilogram", "second", "ampere", "kelvin", "mole", "candela", "newton", "watt", "joule", "pascal", "volt", "hertz"),
	"Science.scientist":         fakerChoice("Michael Faraday", "Marie Curie", "Emmy Noether", "Rosalind Franklin", "Katherine Johnson", "Niels Bohr", "Albert Einstein", "Isaac Newton"),
	"Science.tool":              fakerChoice("microscope", "telescope", "oscilloscope", "spectrometer", "voltmeter", "thermometer", "caliper", "barometer"),
	"Science.quark":             fakerChoice("up", "down", "charm", "strange", "top", "bottom"),
	"Science.leptons":           fakerChoice("electron", "muon", "tau", "electron neutrino", "muon neutrino", "tau neutrino"),
	"Science.bosons":            fakerChoice("photon", "gluon", "W boson", "Z boson", "Higgs boson"),
	"Space.planet":              fakerChoice("Mercury", "Venus", "Earth", "Mars", "Jupiter", "Saturn", "Uranus", "Neptune"),
	"Space.moon":                fakerChoice("Europa", "Ganymede", "Callisto", "Io", "Titan", "Enceladus", "Triton", "Phobos", "Deimos", "Rhea"),
	"Space.galaxy":              fakerChoice("Andromeda", "Milky Way", "Sombrero", "Whirlpool", "Triangulum", "Large Magellanic Cloud", "Small Magellanic Cloud"),
	"Space.nebula":              fakerChoice("Crab Nebula", "Orion Nebula", "Eagle Nebula", "Ring Nebula", "Helix Nebula", "Lagoon Nebula", "Carina Nebula"),
	"Space.star":                fakerChoice("Sirius", "Betelgeuse", "Rigel", "Arcturus", "Vega", "Polaris", "Proxima Centauri", "Altair", "Deneb", "Antares"),
	"Space.agency":              fakerChoice("National Aeronautics and Space Administration", "European Space Agency", "Canadian Space Agency", "Japan Aerospace Exploration Agency", "Indian Space Research Organisation"),
	"Space.agencyAbbreviation":  fakerChoice("NASA", "ESA", "CSA", "JAXA", "ISRO"),
	"Space.meteorite":           fakerChoice("Allende", "Murchison", "Hoba", "Chelyabinsk", "Willamette", "Cape York", "Sikhote-Alin"),
	"Space.company":             fakerChoice("SpaceX", "Blue Origin", "Rocket Lab", "Arianespace", "Sierra Space"),
	"Space.starCluster":         fakerChoice("Pleiades", "Hyades", "Beehive Cluster", "Omega Centauri", "Hercules Cluster", "Double Cluster"),
	"Space.constellation":       fakerChoice("Orion", "Ursa Major", "Ursa Minor", "Cygnus", "Andromeda", "Cassiopeia", "Lyra", "Scorpius", "Crux"),
	"Space.nasaSpaceCraft":      fakerChoice("Voyager 1", "Voyager 2", "New Horizons", "Pioneer 10", "Pioneer 11", "Juno", "Galileo", "Mariner 4", "Parker Solar Probe"),
	"Space.distanceMeasurement": fakerChoice("astronomical unit", "light-year", "parsec", "kiloparsec", "megaparsec"),
}
