package rest

import "github.com/brianvoe/gofakeit/v7"

// Examples span different seasons. These generators do not track live rosters.
var (
	teamCreature = fakerChoice("Bears", "Tigers", "Hawks", "Falcons", "Sharks", "Wolves", "Ravens", "Lions", "Eagles", "Panthers", "Foxes", "Bulls", "Badgers", "Stallions")
	englishClub  = fakerChoice("Arsenal", "Liverpool", "Chelsea", "Manchester City", "Manchester United", "Everton", "Aston Villa", "Newcastle United", "Brighton & Hove Albion", "Leeds United")
)

var sportsFakers = map[string]func() string{
	"Team.state":             gofakeit.State,
	"Team.creature":          teamCreature,
	"Team.name":              func() string { return gofakeit.State() + " " + teamCreature() },
	"Team.sport":             fakerChoice("Baseball", "Basketball", "Football", "Cricket", "Volleyball", "Ice hockey", "Rugby", "Handball", "Lacrosse", "Water polo"),
	"Baseball.positions":     fakerChoice("Pitcher", "Catcher", "First baseman", "Second baseman", "Third baseman", "Shortstop", "Left fielder", "Center fielder", "Right fielder"),
	"Baseball.players":       fakerChoice("Hank Aaron", "Jackie Robinson", "Ichiro Suzuki", "Babe Ruth", "Willie Mays", "Roberto Clemente", "Ken Griffey Jr.", "Derek Jeter"),
	"Baseball.teams":         fakerChoice("Boston Red Sox", "New York Yankees", "Chicago Cubs", "Los Angeles Dodgers", "Seattle Mariners", "Toronto Blue Jays", "San Francisco Giants", "Atlanta Braves"),
	"Baseball.coaches":       fakerChoice("Joe Torre", "Bobby Cox", "Dusty Baker", "Bruce Bochy", "Terry Francona", "Tony La Russa"),
	"Basketball.positions":   fakerChoice("Point guard", "Shooting guard", "Small forward", "Power forward", "Center"),
	"Basketball.players":     fakerChoice("Magic Johnson", "Kobe Bryant", "Larry Bird", "Tim Duncan", "Michael Jordan", "Dirk Nowitzki", "Sue Bird", "Diana Taurasi"),
	"Basketball.teams":       fakerChoice("Los Angeles Lakers", "Boston Celtics", "Chicago Bulls", "Phoenix Suns", "Dallas Mavericks", "New York Knicks", "Seattle Storm", "Las Vegas Aces"),
	"Basketball.coaches":     fakerChoice("Phil Jackson", "Pat Riley", "Gregg Popovich", "Steve Kerr", "Becky Hammon", "Cheryl Reeve"),
	"Cricket.formats":        fakerChoice("Test cricket", "One Day International", "Twenty20", "First-class cricket", "List A cricket"),
	"Cricket.players":        fakerChoice("Sachin Tendulkar", "Brian Lara", "Shane Warne", "Mithali Raj", "Ellyse Perry", "Kumar Sangakkara", "Ben Stokes", "Virat Kohli"),
	"Cricket.teams":          fakerChoice("Australia", "Bangladesh", "England", "India", "New Zealand", "Pakistan", "South Africa", "Sri Lanka", "West Indies"),
	"Cricket.tournaments":    fakerChoice("Cricket World Cup", "T20 World Cup", "Champions Trophy", "Asia Cup", "Indian Premier League", "Big Bash League"),
	"EnglandFootBall.team":   englishClub,
	"EnglandFootBall.league": fakerChoice("Premier League", "EFL Championship", "EFL League One", "EFL League Two", "National League"),
	"Football.positions":     fakerChoice("Goalkeeper", "Centre-back", "Full-back", "Wing-back", "Midfielder", "Winger", "Forward", "Striker"),
	"Football.players":       fakerChoice("Marta", "Zinedine Zidane", "Mia Hamm", "Lionel Messi", "Cristiano Ronaldo", "Alexia Putellas", "Pelé", "Johan Cruyff"),
	"Football.teams":         fakerChoice("Real Madrid", "FC Barcelona", "Bayern Munich", "Juventus", "AC Milan", "Ajax", "Paris Saint-Germain", "Borussia Dortmund", "Boca Juniors", "Liverpool"),
	"Football.coaches":       fakerChoice("Alex Ferguson", "Arsène Wenger", "Pep Guardiola", "Carlo Ancelotti", "Sarina Wiegman", "Jürgen Klopp"),
	"Football.competitions":  fakerChoice("FIFA World Cup", "UEFA Champions League", "Copa América", "Copa Libertadores", "FA Cup", "UEFA Europa League", "Africa Cup of Nations"),
	"Formula1.team":          fakerChoice("Ferrari", "McLaren", "Mercedes", "Williams", "Red Bull Racing", "Renault", "Lotus", "Aston Martin"),
	"Formula1.driver":        fakerChoice("Ayrton Senna", "Alain Prost", "Michael Schumacher", "Lewis Hamilton", "Fernando Alonso", "Sebastian Vettel", "Max Verstappen", "Niki Lauda"),
	"Formula1.circuit":       fakerChoice("Silverstone Circuit", "Circuit de Monaco", "Suzuka Circuit", "Circuit de Spa-Francorchamps", "Autodromo Nazionale Monza", "Interlagos", "Hungaroring"),
	"Formula1.grandPrix":     fakerChoice("British Grand Prix", "Monaco Grand Prix", "Japanese Grand Prix", "Belgian Grand Prix", "Italian Grand Prix", "Brazilian Grand Prix", "Hungarian Grand Prix"),
	"Volleyball.position":    fakerChoice("Setter", "Libero", "Outside hitter", "Middle blocker", "Opposite hitter", "Defensive specialist"),
	"Volleyball.team":        fakerChoice("Brazil", "France", "Italy", "Poland", "Japan", "United States", "Serbia", "Türkiye", "Germany", "Canada"),
	"Volleyball.player":      fakerChoice("Giba", "Karch Kiraly", "Zhu Ting", "Paola Egonu", "Earvin N'Gapeth", "Kim Yeon-koung", "Bruno Rezende"),
	"Volleyball.coach":       fakerChoice("Bernardo Rezende", "Karch Kiraly", "Julio Velasco", "Lang Ping", "Giovanni Guidetti", "Andrea Giani"),
	"Volleyball.formation":   fakerChoice("4-2", "5-1", "6-2"),
}
