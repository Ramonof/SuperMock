package rest

import "github.com/brianvoe/gofakeit/v7"

var (
	coffeeStart     = fakerChoice("Early", "Copper", "Amber", "Midnight", "Velvet", "Golden", "Silver", "Morning", "Autumn", "Emerald")
	coffeeEnd       = fakerChoice("Trail", "Peak", "Harbor", "Grove", "River", "Valley", "Coast", "Cloud", "Horizon", "Sunrise")
	restaurantStart = fakerChoice("Copper", "Little", "Blue", "Wild", "Green", "Golden", "Old", "Red", "Happy", "Silver")
	restaurantEnd   = fakerChoice("Fork", "Kitchen", "Table", "Garden", "Spoon", "Terrace", "Hearth", "Orchard", "Bistro", "Pantry")
)

var foodFakers = map[string]func() string{
	"Food.ingredient": fakerChoice("olive oil", "basmati rice", "sea salt", "rolled oats", "coconut milk", "chickpeas", "butter", "honey", "flour", "almonds", "tofu", "yogurt", "lentils", "brown sugar"),
	"Food.spice":      fakerChoice("turmeric", "cinnamon", "cardamom", "star anise", "smoked paprika", "nutmeg", "black pepper", "cumin", "saffron", "ginger"),
	"Food.dish": func() string {
		generators := [...]func() string{gofakeit.Breakfast, gofakeit.Lunch, gofakeit.Dinner}
		return generators[gofakeit.Number(0, len(generators)-1)]()
	},
	"Food.fruit":             gofakeit.Fruit,
	"Food.vegetable":         gofakeit.Vegetable,
	"Food.sushi":             fakerChoice("salmon nigiri", "tuna maki", "avocado roll", "cucumber roll", "inari sushi", "shrimp nigiri", "chirashi", "tamago nigiri"),
	"Food.measurement":       fakerChoice("teaspoon", "tablespoon", "cup", "pinch", "gram", "kilogram", "millilitre", "litre", "ounce", "pound"),
	"Coffee.descriptor":      fakerChoice("floral", "fruity", "nutty", "chocolatey", "earthy", "bright", "sweet", "spicy", "balanced", "smooth"),
	"Coffee.name1":           coffeeStart,
	"Coffee.name2":           coffeeEnd,
	"Coffee.body":            fakerChoice("light", "medium", "full", "creamy", "silky", "syrupy", "round"),
	"Coffee.country":         fakerChoice("Ethiopia", "Brazil", "Colombia", "Kenya", "Peru", "Guatemala", "Costa Rica", "Vietnam", "Indonesia", "Rwanda"),
	"Coffee.region":          fakerChoice("Sidama", "Yirgacheffe", "Antigua", "Huila", "Nyeri", "Tarrazú", "Minas Gerais", "Sumatra", "Kona"),
	"Coffee.variety":         fakerChoice("Bourbon", "Typica", "Caturra", "Catuai", "Gesha", "Pacamara", "SL28", "Maragogipe"),
	"Coffee.notes":           fakerChoice("dark chocolate and hazelnut", "lemon zest and honey", "jasmine and peach", "plum and caramel", "blackcurrant and grapefruit", "almond and vanilla"),
	"Coffee.blendName":       func() string { return coffeeStart() + " " + coffeeEnd() },
	"Coffee.intensifier":     fakerChoice("lightly", "delicately", "intensely", "exceptionally", "subtly", "distinctly"),
	"Beer.name":              gofakeit.BeerName,
	"Beer.style":             gofakeit.BeerStyle,
	"Beer.hop":               gofakeit.BeerHop,
	"Beer.yeast":             gofakeit.BeerYeast,
	"Beer.malt":              gofakeit.BeerMalt,
	"Dessert.variety":        gofakeit.Dessert,
	"Dessert.topping":        fakerChoice("caramel", "toasted coconut", "chopped walnuts", "cocoa powder", "whipped cream", "chocolate chips", "fresh raspberries"),
	"Dessert.flavor":         fakerChoice("vanilla", "strawberry", "pistachio", "chocolate", "mint", "lemon", "salted caramel", "coffee", "mango"),
	"Restaurant.name":        func() string { return restaurantStart() + " " + restaurantEnd() },
	"Restaurant.namePrefix":  restaurantStart,
	"Restaurant.nameSuffix":  restaurantEnd,
	"Restaurant.type":        fakerChoice("café", "bistro", "diner", "pizzeria", "steakhouse", "bakery", "brasserie", "noodle bar", "buffet"),
	"Restaurant.description": fakerChoice("Neighborhood café with a shaded courtyard.", "Small plates and seasonal specials.", "Family-run bakery serving breakfast and lunch.", "Open kitchen with a wood-fired oven.", "Casual dining with a waterfront view."),
	"Restaurant.review":      fakerChoice("The bread arrived warm and the service was quick.", "Try the soup of the day.", "The lunch menu changes every week.", "We enjoyed the food but waited for a table.", "Save room for dessert."),
}
