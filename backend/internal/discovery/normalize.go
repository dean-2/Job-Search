package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	stdhtml "html"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

func cleanPosting(posting Posting) (normalized, bool) {
	link, err := canonicalLink(posting.URL)
	if err != nil {
		return normalized{}, false
	}
	posting.URL = link
	posting.ExternalID = limitText(posting.ExternalID, 2048)
	posting.Title = plain(posting.Title, 300)
	posting.Company = plain(posting.Company, 250)
	posting.Location = plain(posting.Location, 350)
	posting.EmploymentType = employment(plain(posting.EmploymentType, 100))
	posting.Remote = posting.Remote || strings.Contains(words(posting.Location), " remote ")
	text := plain(posting.Description, 50000)
	if posting.ExternalID == "" || posting.ExternalID == "0" || posting.Title == "" || posting.Company == "" || text == "" {
		return normalized{}, false
	}
	posting.Description = limitText(posting.Description, 100000)
	category := roleCategory(posting.Title)
	fingerprint := strings.Join([]string{
		words(posting.Company), words(posting.Title), words(posting.Location), words(text),
	}, "\x00")
	hash := sha256.Sum256([]byte(fingerprint))
	return normalized{
		Posting: posting, SearchableDescription: text, CanonicalHash: hex.EncodeToString(hash[:]),
		Category: category, Eligible: coarse(posting, category),
	}, true
}

func canonicalLink(value string) (string, error) {
	address, err := publicURL(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	address.Host = strings.ToLower(address.Hostname())
	address.Path = strings.TrimRight(address.Path, "/")
	address.RawPath = ""
	address.Fragment = ""
	query := address.Query()
	for key := range query {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "utm_") || lower == "gh_src" || lower == "lever-source" || lower == "source" {
			query.Del(key)
		}
	}
	address.RawQuery = query.Encode()
	return address.String(), nil
}

func plain(value string, maximum int) string {
	tokenization := html.NewTokenizer(strings.NewReader(stdhtml.UnescapeString(value)))
	var result strings.Builder
	ignored := ""
	for {
		switch tokenization.Next() {
		case html.ErrorToken:
			return limitText(result.String(), maximum)
		case html.StartTagToken:
			tag, _ := tokenization.TagName()
			switch string(tag) {
			case "script", "style":
				ignored = string(tag)
			case "br", "p", "li", "div", "tr", "h1", "h2", "h3", "h4":
				result.WriteByte(' ')
			}
		case html.EndTagToken:
			tag, _ := tokenization.TagName()
			if string(tag) == ignored {
				ignored = ""
			}
			switch string(tag) {
			case "p", "li", "div", "tr", "h1", "h2", "h3", "h4":
				result.WriteByte(' ')
			}
		case html.TextToken:
			if ignored == "" {
				result.Write(tokenization.Text())
			}
		}
	}
}

func limitText(value string, max int) string {
	value = strings.Join(strings.Fields(strings.ReplaceAll(strings.ToValidUTF8(value, ""), "\x00", "")), " ")
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max])
	}
	return value
}

func words(value string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(value), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsNumber(char) && char != '+' && char != '#'
	}), " ") + " "
}

func containsTerm(text string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(text, " "+term+" ") {
			return true
		}
	}
	return false
}

func roleCategory(title string) string {
	title = words(title)
	switch {
	case containsTerm(title, "web3", "blockchain", "solidity", "smart contract", "protocol engineer"):
		return "blockchain"
	case containsTerm(title, "golang", "go developer", "go engineer", "systems", "distributed systems", "platform engineer"):
		return "systems"
	case containsTerm(title, "backend", "back end", "server side"):
		return "backend"
	case containsTerm(title, "software", "full stack", "developer", "sde", "engineering intern"):
		return "software"
	default:
		return ""
	}
}

func employment(value string) string {
	switch {
	case containsTerm(words(value), "intern", "internship", "co op"):
		return "internship"
	case containsTerm(words(value), "full time", "fulltime", "permanent"):
		return "full_time"
	case containsTerm(words(value), "part time", "parttime"):
		return "part_time"
	case containsTerm(words(value), "contract", "contractor", "temporary"):
		return "contract"
	default:
		return strings.ToLower(value)
	}
}

func coarse(posting Posting, category string) bool {
	if category == "" || containsTerm(words(posting.Title), "senior", "staff", "principal", "director", "manager", "lead") {
		return false
	}
	if posting.EmploymentType == "contract" || posting.EmploymentType == "part_time" {
		return false
	}
	return posting.Remote || posting.Location == "" || isIndia(posting.Location)
}

func isIndia(location string) bool {
	return containsTerm(words(location), "india", "bengaluru", "bangalore", "mumbai", "delhi", "hyderabad",
		"pune", "chennai", "gurugram", "gurgaon", "noida", "kolkata", "ahmedabad", "kochi", "jaipur", "indore")
}

func samePostingURL(left, right string) bool {
	a, errA := url.Parse(left)
	b, errB := url.Parse(right)
	return errA == nil && errB == nil && strings.Trim(a.Path, "/") == strings.Trim(b.Path, "/")
}
