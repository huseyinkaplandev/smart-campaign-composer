package seed

var firstNames = []string{
	"Ahmet", "Mehmet", "Mustafa", "Ali", "Hüseyin", "Hasan", "İbrahim", "İsmail", "Osman", "Yusuf",
	"Murat", "Ömer", "Emre", "Burak", "Serkan", "Gökhan", "Barış", "Çağrı", "Doğan", "Uğur",
	"Ayşe", "Fatma", "Emine", "Hatice", "Zeynep", "Elif", "Merve", "Büşra", "Şeyma", "Özge",
	"Gülşen", "Çiğdem", "Derya", "Esra", "Sevgi", "Tuğba", "Yağmur", "Ebru", "İrem", "Nur",
}

// longFirstNames are rare on purpose: they let later slices exercise the
// per-recipient SMS length check with real seed data.
var longFirstNames = []string{
	"Muhammed Mustafa Abdurrahman",
	"Ayşegül Gülşen Şükriye Nurhayat",
	"Abdülkadir Muhammet Sıddık",
}

var lastNames = []string{
	"Yılmaz", "Kaya", "Demir", "Şahin", "Çelik", "Yıldız", "Yıldırım", "Öztürk", "Aydın", "Özdemir",
	"Arslan", "Doğan", "Kılıç", "Aslan", "Çetin", "Kara", "Koç", "Kurt", "Özkan", "Şimşek",
	"Polat", "Erdoğan", "Güneş", "Aksoy", "Bulut", "Keskin", "Ünal", "Tekin", "Avcı", "Uçar",
}

type weightedCity struct {
	name   string
	weight int
}

// Weights sum to 100.
var cities = []weightedCity{
	{"İstanbul", 35},
	{"Ankara", 15},
	{"İzmir", 12},
	{"Bursa", 8},
	{"Antalya", 7},
	{"Adana", 6},
	{"Konya", 5},
	{"Gaziantep", 5},
	{"Trabzon", 4},
	{"Eskişehir", 3},
}
