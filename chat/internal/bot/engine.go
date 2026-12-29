package bot

import (
	"context"
	"strings"
	"unicode"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/rag"
)

const routeMyAppointments = "/my-appointments"

type Intent string

const (
	IntentGreeting      Intent = "greeting"
	IntentHowToBook     Intent = "how_to_book"
	IntentPickDoctor    Intent = "pick_doctor"
	IntentSlotSelection Intent = "slot_selection"
	IntentPayment       Intent = "payment"
	IntentCancelAppt    Intent = "cancel_appointment"
	IntentViewAppts     Intent = "view_appointments"
	IntentDoctorProfile Intent = "doctor_profile"
	IntentContactAdmin  Intent = "contact_admin"
	IntentFallback      Intent = "fallback"
)

type Response struct {
	Text      string   `json:"text"`
	Options   []Option `json:"options,omitempty"`
	Metadata  Metadata `json:"metadata"`
	NextState string   `json:"-"`
}

type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type SourceRef struct {
	Doc     string `json:"doc"`
	Section string `json:"section"`
	Label   string `json:"label"`
}

type LinkRef struct {
	Route string `json:"route"`
	Label string `json:"label"`
}

type Metadata struct {
	Action  string      `json:"action,omitempty"`
	Route   string      `json:"route,omitempty"`
	Intent  string      `json:"intent"`
	Sources []SourceRef `json:"sources,omitempty"`
	Links   []LinkRef   `json:"links,omitempty"`
}

type Engine struct {
	language string
	embed    *EmbedClassifier
}

func NewEngine(lang string) *Engine {
	return NewEngineWithEmbed(lang, nil)
}

// NewEngineWithEmbed installs the optional embedding-first classifier. A nil
// classifier keeps the keyword-only path identical to NewEngine.
func NewEngineWithEmbed(lang string, embed *EmbedClassifier) *Engine {
	if !IsValidLang(lang) {
		lang = "en"
	}
	return &Engine{language: lang, embed: embed}
}

// Lang reports the engine locale, for user-visible fallback text.
func (e *Engine) Lang() string { return e.language }

func (e *Engine) Process(userMessage, state string) Response {
	return e.ProcessContext(context.Background(), userMessage, state)

}

func (e *Engine) ProcessContext(ctx context.Context, userMessage, state string) Response {
	intent := e.classifyWithEmbed(ctx, userMessage, state)
	trans := GetTranslation(e.language)

	switch intent {

	case IntentGreeting:
		return Response{
			Text:      trans.Greeting,
			Options:   e.mainMenu(trans),
			Metadata:  Metadata{Intent: string(IntentGreeting)},
			NextState: "awaiting_topic",
		}

	case IntentHowToBook:
		return Response{
			Text: trans.HowToBook,
			Options: []Option{
				{Label: trans.ShowMeDocsBtn, Value: "pick_doctor"},
				{Label: trans.MyAppointmentsBtn, Value: "view_appointments"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Intent: string(IntentHowToBook)},
			NextState: "awaiting_booking_action",
		}

	case IntentPickDoctor:
		return Response{
			Text: trans.PickDoctorInfo,
			Options: []Option{
				{Label: trans.BrowseAllDocsBtn, Value: "navigate_doctors"},
				{Label: trans.HowToBookBtn, Value: "how_to_book"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Action: "navigate", Route: "/doctors", Intent: string(IntentPickDoctor)},
			NextState: "awaiting_topic",
		}

	case IntentSlotSelection:
		return Response{
			Text: trans.SlotSelectionInfo,
			Options: []Option{
				{Label: trans.FindDoctorBtn, Value: "navigate_doctors"},
				{Label: trans.AboutPaymentBtn, Value: "payment"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Intent: string(IntentSlotSelection)},
			NextState: "awaiting_topic",
		}

	case IntentPayment:
		return Response{
			Text: trans.PaymentInfo,
			Options: []Option{
				{Label: trans.GoMyApptsBtn, Value: "navigate_appointments"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Action: "navigate", Route: routeMyAppointments, Intent: string(IntentPayment)},
			NextState: "awaiting_topic",
		}

	case IntentCancelAppt:
		return Response{
			Text: trans.CancelApptInfo,
			Options: []Option{
				{Label: trans.GoToMyApptsBtn, Value: "navigate_appointments"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Intent: string(IntentCancelAppt)},
			NextState: "awaiting_topic",
		}

	case IntentViewAppts:
		return Response{
			Text: trans.ViewApptsInfo,
			Options: []Option{
				{Label: trans.OpenMyApptsBtn, Value: "navigate_appointments"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Action: "navigate", Route: routeMyAppointments, Intent: string(IntentViewAppts)},
			NextState: "awaiting_topic",
		}

	case IntentDoctorProfile:
		return Response{
			Text: trans.DoctorProfileInfo,
			Options: []Option{
				{Label: trans.BrowseDocsBtn, Value: "navigate_doctors"},
				{Label: trans.HowToBookBtn, Value: "how_to_book"},
				{Label: trans.MainMenuBtn, Value: "main_menu"},
			},
			Metadata:  Metadata{Action: "navigate", Route: "/doctors", Intent: string(IntentDoctorProfile)},
			NextState: "awaiting_topic",
		}

	case IntentContactAdmin:
		return Response{
			Text:      trans.ContactAdminMsg,
			Options:   []Option{},
			Metadata:  Metadata{Action: "escalate", Intent: string(IntentContactAdmin)},
			NextState: "waiting_admin",
		}

	default:
		fallbackText := trans.FallbackMsg
		if contextualHint := e.contextualFallback(userMessage, trans); contextualHint != "" {
			fallbackText = contextualHint
		}
		// Gated triage hook: no-op unless CHAT_TRIAGE_ENABLED,
		// ML_FEATURE_STORE_ENABLED and a valid CHAT_TRIAGE_DEADLINE are set.
		if triageText, ok := e.triageFallback(ctx, userMessage, trans); ok {
			fallbackText = triageText
		}
		return Response{
			Text:      fallbackText,
			Options:   e.mainMenu(trans),
			Metadata:  Metadata{Intent: string(IntentFallback)},
			NextState: state,
		}
	}
}

func (e *Engine) classifyWithEmbed(ctx context.Context, msg, state string) Intent {
	if ctx == nil {
		ctx = context.Background()
	}
	raw := normalize(msg)
	if _, ok := classifyExact(raw); ok {
		return classify(msg, state)
	}
	fallback := classify(msg, state)
	// Explicit human-support requests are deterministic; model ranking must
	// never replace the admin handoff.
	if fallback == IntentContactAdmin {
		return fallback
	}
	if e != nil && e.embed != nil && e.embed.Enabled() {
		safe, _ := rag.Redact(msg)
		if intent, _, ok := e.embed.Classify(ctx, safe, e.language); ok {
			return intent
		}
	}
	return fallback
}

func (e *Engine) contextualFallback(msg string, trans Translation) string {
	raw := normalize(msg)

	switch {
	case containsAny(raw, "price", "cost", "fee", "expensive", "cheap", "precio", "costo", "tarifa", "barato", "caro"):
		return trans.FallbackPriceHint
	case containsAny(raw, "doctor", "medico", "specialist", "especialista", "physician"):
		return trans.FallbackDoctorHint
	case containsAny(raw, "appointment", "cita", "reserva", "book", "reservar", "agendar", "schedule"):
		return trans.FallbackBookingHint
	case containsAny(raw, "pay", "pagar", "pago", "stripe", "cash", "card", "tarjeta"):
		return trans.FallbackPaymentHint
	case containsAny(raw, "cancel", "cancelar", "delete", "eliminar", "remove"):
		return trans.FallbackCancelHint
	case containsAny(raw, "help", "ayuda", "assist", "asistencia", "support", "soporte"):
		return trans.FallbackHelpHint
	case containsAny(raw, "problem", "error", "issue", "fail", "problema", "fallo", "no funciona", "not working"):
		return trans.FallbackIssueHint
	}
	return ""
}

func classifyExact(raw string) (Intent, bool) {
	// raw is already normalized: normalize() turns '_' and '-' into spaces.
	switch raw {
	case "main menu", "menu", "start", "inicio", "comenzar", "empezar":
		return IntentGreeting, true
	case "hello", "hi", "hey", "hola", "buenas", "buenos dias",
		"good morning", "good afternoon", "good evening":
		return IntentGreeting, true
	case "how to book", "book", "booking", "how do i book", "como reservo":
		return IntentHowToBook, true
	case "pick doctor", "find doctor", "navigate doctors", "doctors", "medicos":
		return IntentPickDoctor, true
	case "slot selection", "slots", "time", "schedule", "slot", "horario", "horarios":
		return IntentSlotSelection, true
	case "payment", "pay", "stripe", "cash", "cod", "pago", "pagar":
		return IntentPayment, true
	case "cancel appointment", "cancel", "cancelar", "cancelar cita":
		return IntentCancelAppt, true
	case "view appointments", "navigate appointments", "my appointments",
		"appointments", "mis citas", "citas":
		return IntentViewAppts, true
	case "doctor profile", "profile", "perfil":
		return IntentDoctorProfile, true
	case "contact admin", "human", "administrator", "administrador",
		"talk to someone", "hablar con alguien":
		return IntentContactAdmin, true
	}
	return "", false
}

func classify(msg, state string) Intent {
	raw := normalize(msg)

	if intent, ok := classifyExact(raw); ok {
		return intent
	}

	switch {
	// Más específicos primero: cancelar, ver citas
	case containsAny(raw,
		"cancel", "delete", "remove", "cancelar", "eliminar", "borrar",
		"no quiero", "ya no quiero"):
		return IntentCancelAppt

	case containsAny(raw,
		"my appointment", "my appointments", "mis citas", "mis reservas",
		"history", "historial", "past", "upcoming", "view", "ver mis"):
		return IntentViewAppts

	// Luego genéricos
	case containsAny(raw,
		"book", "appointment", "schedule", "reserve", "reservar", "agendar",
		"quiero una cita", "necesito cita", "necesito una", "how do i", "como hago"):
		return IntentHowToBook

	case containsAny(raw,
		"slot", "time", "horario", "available", "disponible", "when", "cuando",
		"what time", "que hora", "fecha", "date"):
		return IntentSlotSelection

	case containsAny(raw,
		"pay", "payment", "pagar", "pago", "stripe", "cash", "efectivo",
		"card", "tarjeta", "cost", "costo", "precio", "fee", "tarifa",
		"how much", "cuanto"):
		return IntentPayment

	case containsAny(raw,
		"profile", "perfil", "info", "information", "informacion",
		"experience", "experiencia", "about doctor", "about the doctor",
		"sobre el medico", "credentials", "degree", "titulo"):
		return IntentDoctorProfile

	case containsAny(raw,
		"find", "doctor", "medico", "specialist", "especialista",
		"physician", "surgeon", "who", "which doctor", "que medico",
		"list", "lista", "browse", "search"):
		return IntentPickDoctor

	case containsAny(raw,
		"admin", "human", "person", "persona", "help me", "ayudame",
		"support", "soporte", "agent", "agente", "talk", "hablar",
		"necesito ayuda", "i need help", "real person", "persona real"):
		return IntentContactAdmin

	case containsAny(raw,
		"hi", "hello", "hey", "hola", "good", "greet", "welcome"):
		return IntentGreeting
	}

	if isOrientationQuery(raw) {
		return IntentGreeting
	}

	return IntentFallback
}

func isOrientationQuery(raw string) bool {
	orientationPhrases := []string{
		// English
		"what can i do", "what can you do", "what do you do",
		"what are my options", "what are the options",
		"how does this work", "how does it work",
		"how can you help", "how can i use this",
		"what is this", "what is prescripto",
		"tell me more", "tell me about",
		"i need help", "can you help me",
		"show me", "show options", "show menu",
		"what features", "what services", "services",
		"options", "features", "capabilities",
		"get started", "getting started",
		"i'm new", "im new", "first time",
		"guide me", "guide", "tutorial",
		// Spanish (all without accents to match normalize())
		"que puedo hacer",
		"que puedes hacer",
		"que opciones tengo",
		"como funciona",
		"como me ayudas",
		"que es esto",
		"cuentame mas",
		"necesito ayuda", "puedes ayudarme",
		"mostrame", "mostrar opciones",
		"que servicios",
		"opciones", "servicios",
		"empezar", "como empiezo",
		"soy nuevo", "es mi primera vez",
		"guia", "ayudame",
	}

	for _, phrase := range orientationPhrases {
		if strings.Contains(raw, phrase) {
			return true
		}
	}
	return false
}

// normalize lowercases s, folds Spanish diacritics (á→a, é→e, í→i,
// ó→o, ú→u, ñ→n), maps spaces, hyphens and underscores to a single
// space and drops every other punctuation mark. The result is trimmed
// with collapsed inner whitespace and feeds intent matching.
// Mirrored by normalizeSearch() in frontend/src/utils/specialityUtils.js
// and admin/src/utils/specialityUtils.js — keep the three in sync.
// Complexity O(n) in the length of s.
func normalize(msg string) string {
	var b strings.Builder
	b.Grow(len(msg))

	for _, r := range strings.ToLower(msg) {
		switch {
		case r == 'á' || r == 'à' || r == 'ä' || r == 'â':
			b.WriteRune('a')
		case r == 'é' || r == 'è' || r == 'ë' || r == 'ê':
			b.WriteRune('e')
		case r == 'í' || r == 'ì' || r == 'ï' || r == 'î':
			b.WriteRune('i')
		case r == 'ó' || r == 'ò' || r == 'ö' || r == 'ô':
			b.WriteRune('o')
		case r == 'ú' || r == 'ù' || r == 'ü' || r == 'û':
			b.WriteRune('u')
		case r == 'ñ':
			b.WriteRune('n')
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(r)
		case unicode.IsSpace(r), r == '-', r == '_':
			// Convert hyphens and underscores to spaces for proper word splitting
			b.WriteRune(' ')
		}
	}

	return strings.Join(strings.Fields(b.String()), " ")
}

func matchesWord(word string, keyword string) bool {
	// Exact match
	if word == keyword {
		return true
	}
	// Handle plurals: appointment/appointments, doctor/doctors, etc.
	if word == keyword+"s" || keyword == word+"s" {
		return true
	}
	// Handle -es ending: search/searches
	if word == keyword+"es" || keyword == word+"es" {
		return true
	}
	return false
}

func containsAny(text string, keywords ...string) bool {
	words := strings.Fields(text)

	for _, keyword := range keywords {
		// Para keywords multi-palabra, usa substring matching
		if strings.Contains(" "+text+" ", " "+keyword+" ") {
			return true
		}

		// Para keywords de una palabra, usa word matching
		if !strings.Contains(keyword, " ") {
			for _, word := range words {
				if matchesWord(word, keyword) {
					return true
				}
			}
		}
	}
	return false
}

func containsAnyPartial(text string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func (e *Engine) mainMenu(trans Translation) []Option {
	return []Option{
		{Label: trans.HowToBookBtn, Value: "how_to_book"},
		{Label: trans.FindDoctorBtn, Value: "pick_doctor"},
		{Label: trans.MyAppointmentsBtn, Value: "view_appointments"},
		{Label: trans.PaymentMethodsBtn, Value: "payment"},
		{Label: trans.CancelApptBtn, Value: "cancel_appointment"},
		{Label: trans.ContactAdminBtn, Value: "contact_admin"},
	}
}
