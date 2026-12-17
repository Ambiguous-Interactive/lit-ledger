package recommendations

import (
	"strings"
)

// AwardList represents a curated award list with its winning books.
type AwardList struct {
	Name        string
	Description string
	Books       []AwardBook
}

// AwardBook is a book entry in an award list.
type AwardBook struct {
	Title  string
	Author string
	Year   int
}

// AwardMatch pairs a book with the award it won.
type AwardMatch struct {
	Book      AwardBook
	AwardName string
}

// AllAwardLists returns all embedded award list data.
func AllAwardLists() []AwardList {
	return []AwardList{
		hugoAwardWinners(),
		nebulaAwardWinners(),
		pulitzerFictionWinners(),
		nationalBookAwardWinners(),
		bookerPrizeWinners(),
	}
}

// FindAwardBooks searches all award lists for books matching the given title
// (case-insensitive substring match). Returns matching entries with their award name.
func FindAwardBooks(title string) []AwardMatch {
	var matches []AwardMatch
	lowerTitle := strings.ToLower(title)
	for _, list := range AllAwardLists() {
		for _, book := range list.Books {
			if strings.Contains(strings.ToLower(book.Title), lowerTitle) ||
				strings.Contains(strings.ToLower(book.Author), lowerTitle) {
				matches = append(matches, AwardMatch{
					Book:      book,
					AwardName: list.Name,
				})
			}
		}
	}
	return matches
}

// AwardRecommendations returns award-winning books not already in the library.
// It interleaves results from each award list round-robin so that all lists
// are represented, skipping books whose lowercased title is in ownedTitles.
func AwardRecommendations(ownedTitles map[string]bool, limit int) []AwardMatch {
	if limit <= 0 {
		limit = 20
	}
	lists := AllAwardLists()
	var results []AwardMatch
	maxBooks := 0
	for _, l := range lists {
		if len(l.Books) > maxBooks {
			maxBooks = len(l.Books)
		}
	}
	for i := 0; i < maxBooks && len(results) < limit; i++ {
		for _, list := range lists {
			if i >= len(list.Books) {
				continue
			}
			book := list.Books[i]
			if ownedTitles[strings.ToLower(book.Title)] {
				continue
			}
			results = append(results, AwardMatch{Book: book, AwardName: list.Name})
			if len(results) >= limit {
				return results
			}
		}
	}
	return results
}

// ---------------------------------------------------------------------------
// Award data: real winners from 2015-2024
// ---------------------------------------------------------------------------

func hugoAwardWinners() AwardList {
	return AwardList{
		Name:        "Hugo Award for Best Novel",
		Description: "Annual award for the best science fiction or fantasy novel, voted on by members of the World Science Fiction Convention.",
		Books: []AwardBook{
			{Title: "The Three-Body Problem", Author: "Liu Cixin", Year: 2015},
			{Title: "The Fifth Season", Author: "N.K. Jemisin", Year: 2016},
			{Title: "The Obelisk Gate", Author: "N.K. Jemisin", Year: 2017},
			{Title: "The Stone Sky", Author: "N.K. Jemisin", Year: 2018},
			{Title: "The Calculating Stars", Author: "Mary Robinette Kowal", Year: 2019},
			{Title: "A Memory Called Empire", Author: "Arkady Martine", Year: 2020},
			{Title: "Network Effect", Author: "Martha Wells", Year: 2021},
			{Title: "A Desolation Called Peace", Author: "Arkady Martine", Year: 2022},
			{Title: "Nettle & Bone", Author: "T. Kingfisher", Year: 2023},
			{Title: "Some Desperate Glory", Author: "Emily Tesh", Year: 2024},
		},
	}
}

func nebulaAwardWinners() AwardList {
	return AwardList{
		Name:        "Nebula Award for Best Novel",
		Description: "Annual award for the best science fiction or fantasy novel, presented by the Science Fiction and Fantasy Writers Association.",
		Books: []AwardBook{
			{Title: "Annihilation", Author: "Jeff VanderMeer", Year: 2015},
			{Title: "Uprooted", Author: "Naomi Novik", Year: 2016},
			{Title: "All the Birds in the Sky", Author: "Charlie Jane Anders", Year: 2017},
			{Title: "The Stone Sky", Author: "N.K. Jemisin", Year: 2018},
			{Title: "The Calculating Stars", Author: "Mary Robinette Kowal", Year: 2019},
			{Title: "A Song for a New Day", Author: "Sarah Pinsker", Year: 2020},
			{Title: "Network Effect", Author: "Martha Wells", Year: 2021},
			{Title: "A Master of Djinn", Author: "P. Djeli Clark", Year: 2022},
			{Title: "Nettle & Bone", Author: "T. Kingfisher", Year: 2023},
			{Title: "Witch King", Author: "Martha Wells", Year: 2024},
		},
	}
}

func pulitzerFictionWinners() AwardList {
	return AwardList{
		Name:        "Pulitzer Prize for Fiction",
		Description: "Annual award for distinguished fiction by an American author, preferably dealing with American life.",
		Books: []AwardBook{
			{Title: "All the Light We Cannot See", Author: "Anthony Doerr", Year: 2015},
			{Title: "The Sympathizer", Author: "Viet Thanh Nguyen", Year: 2016},
			{Title: "The Underground Railroad", Author: "Colson Whitehead", Year: 2017},
			{Title: "Less", Author: "Andrew Sean Greer", Year: 2018},
			{Title: "The Overstory", Author: "Richard Powers", Year: 2019},
			{Title: "The Nickel Boys", Author: "Colson Whitehead", Year: 2020},
			{Title: "The Night Watchman", Author: "Louise Erdrich", Year: 2021},
			{Title: "The Netanyahus", Author: "Joshua Cohen", Year: 2022},
			{Title: "Demon Copperhead", Author: "Barbara Kingsolver", Year: 2023},
			{Title: "Night Watch", Author: "Jayne Anne Phillips", Year: 2024},
		},
	}
}

func nationalBookAwardWinners() AwardList {
	return AwardList{
		Name:        "National Book Award for Fiction",
		Description: "Annual American literary award recognizing outstanding fiction.",
		Books: []AwardBook{
			{Title: "Redeployment", Author: "Phil Klay", Year: 2015},
			{Title: "The Sellout", Author: "Paul Beatty", Year: 2016},
			{Title: "Sing, Unburied, Sing", Author: "Jesmyn Ward", Year: 2017},
			{Title: "The Friend", Author: "Sigrid Nunez", Year: 2018},
			{Title: "Trust Exercise", Author: "Susan Choi", Year: 2019},
			{Title: "Interior Chinatown", Author: "Charles Yu", Year: 2020},
			{Title: "The Sentence", Author: "Louise Erdrich", Year: 2021},
			{Title: "Trust", Author: "Hernan Diaz", Year: 2022},
			{Title: "The Heaven & Earth Grocery Store", Author: "James McBride", Year: 2023},
			{Title: "Perma Red", Author: "Debra Magpie Earling", Year: 2024},
		},
	}
}

func bookerPrizeWinners() AwardList {
	return AwardList{
		Name:        "Booker Prize",
		Description: "Leading literary prize awarded for the best novel written in English and published in the UK or Ireland.",
		Books: []AwardBook{
			{Title: "A Brief History of Seven Killings", Author: "Marlon James", Year: 2015},
			{Title: "The Sellout", Author: "Paul Beatty", Year: 2016},
			{Title: "Lincoln in the Bardo", Author: "George Saunders", Year: 2017},
			{Title: "Milkman", Author: "Anna Burns", Year: 2018},
			{Title: "The Testaments", Author: "Margaret Atwood", Year: 2019},
			{Title: "Shuggie Bain", Author: "Douglas Stuart", Year: 2020},
			{Title: "The Promise", Author: "Damon Galgut", Year: 2021},
			{Title: "The Seven Moons of Maali Almeida", Author: "Shehan Karunatilaka", Year: 2022},
			{Title: "Prophet Song", Author: "Paul Lynch", Year: 2023},
			{Title: "Orbital", Author: "Samantha Harvey", Year: 2024},
		},
	}
}
