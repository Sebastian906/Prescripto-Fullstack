package bot

import (
	"fmt"
	"strings"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

type pageLink struct {
	route   string
	labelEN string
	labelES string
}

// ponytail: explicit table of real SPA routes; keep in sync with frontend/src/App.jsx.
var pages = map[string]pageLink{
	"/":                {"/", "Home", "Inicio"},
	"/doctors":         {"/doctors", "Find a doctor", "Buscar médicos"},
	"/my-appointments": {"/my-appointments", "My appointments", "Mis citas"},
	"/my-profile":      {"/my-profile", "My profile", "Mi perfil"},
	"/login":           {"/login", "Log in", "Iniciar sesión"},
	"/contact":         {"/contact", "Contact", "Contacto"},
}

// sectionRoutes maps manual headings to the patient pages that implement them.
var sectionRoutes = map[string][]string{
	"What You Can Do":                              {"/doctors", "/my-appointments"},
	"System Navigation":                            {"/"},
	"Main Menu":                                    {"/"},
	"Interface Layout":                             {"/"},
	"Registration and Authentication":              {"/login"},
	"Creating Your Account":                        {"/login"},
	"OAuth Authentication":                         {"/login"},
	"Resetting Your Password":                      {"/login"},
	"Updating Your Profile":                        {"/my-profile"},
	"Doctor Search and Browsing":                   {"/doctors"},
	"Accessing the Doctor Directory":               {"/doctors"},
	"Search Functionality":                         {"/doctors"},
	"Filtering Options":                            {"/doctors"},
	"Doctor Profile Overview":                      {"/doctors"},
	"Viewing Full Doctor Profile":                  {"/doctors"},
	"Comparing Doctors":                            {"/doctors"},
	"Booking an Appointment":                       {"/doctors"},
	"Starting the Booking Process":                 {"/doctors"},
	"Step 1: Select Appointment Date":              {"/doctors"},
	"Step 2: Select Appointment Time":              {"/doctors"},
	"Step 3: Enter Your Information":               {"/doctors"},
	"Step 4: Appointment Summary":                  {"/doctors"},
	"Step 5: Payment and Confirmation":             {"/my-appointments"},
	"Booking Confirmation":                         {"/my-appointments"},
	"Managing Appointments":                        {"/my-appointments"},
	"Accessing Your Appointments":                  {"/my-appointments"},
	"Appointment Status":                           {"/my-appointments"},
	"Appointment Details":                          {"/my-appointments"},
	"Rescheduling an Appointment":                  {"/my-appointments"},
	"Cancelling an Appointment":                    {"/my-appointments"},
	"Appointment Reminders":                        {"/my-appointments"},
	"Use Case 1: Booking Your First Appointment":   {"/doctors", "/my-appointments"},
	"Use Case 2: Rescheduling an Appointment":      {"/my-appointments"},
	"Use Case 3: Finding an Affordable Specialist": {"/doctors"},
	"Use Case 5: Viewing Appointment History":      {"/my-appointments"},
	"Account and Authentication":                   {"/login"},
	"Doctors and Appointments":                     {"/doctors", "/my-appointments"},
	"Payments and Fees":                            {"/my-appointments"},
	"Support and Chat":                             {"/contact"},
	"Additional Resources":                         {"/contact"},
	"Getting More Help":                            {"/contact"},
}

// presentRAGAnswer keeps validation on the raw [doc §n] text and turns the final
// answer into readable sources plus links to the matching patient pages.
func presentRAGAnswer(raw string, idx *rag.Index, lang string) string {
	es := strings.HasPrefix(lang, "es")
	text := rag.StripCitations(raw)
	cited := rag.CitedChunks(raw, idx)
	if len(cited) == 0 {
		return text
	}

	var sources, routes []string
	seenSource := make(map[string]bool, len(cited))
	seenRoute := make(map[string]bool, 2)
	for _, ch := range cited {
		src := fmt.Sprintf(`%s — "%s"`, sourceDoc(ch.Doc, es), ch.Section)
		if es {
			src = fmt.Sprintf("%s — «%s»", sourceDoc(ch.Doc, es), ch.Section)
		}
		if !seenSource[src] {
			seenSource[src] = true
			sources = append(sources, src)
		}
		for _, route := range sectionRoutes[ch.Section] {
			if seenRoute[route] {
				continue
			}
			if _, ok := pages[route]; ok {
				seenRoute[route] = true
				routes = append(routes, route)
			}
		}
	}

	var b strings.Builder
	b.WriteString(text)
	if es {
		b.WriteString("\n\nFuente: ")
	} else {
		b.WriteString("\n\nSource: ")
	}
	b.WriteString(strings.Join(sources, "; "))

	if len(routes) > 0 {
		links := make([]string, 0, len(routes))
		for _, route := range routes {
			p := pages[route]
			label := p.labelEN
			if es {
				label = p.labelES
			}
			links = append(links, fmt.Sprintf("[%s](%s)", label, p.route))
		}
		if es {
			b.WriteString("\n\nIr a: ")
		} else {
			b.WriteString("\n\nGo to: ")
		}
		b.WriteString(strings.Join(links, " · "))
	}
	return b.String()
}

func sourceDoc(doc string, es bool) string {
	if doc == "user_manual" {
		if es {
			return "Manual de usuario"
		}
		return "User Manual"
	}
	return doc
}
