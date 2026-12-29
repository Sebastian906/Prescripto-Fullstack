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
	// Manual de usuario (español)
	"Qué Puedes Hacer":                                     {"/doctors", "/my-appointments"},
	"Navegación del Sistema":                               {"/"},
	"Menú Principal":                                       {"/"},
	"Diseño de la Interfaz":                                {"/"},
	"Registro y Autenticación":                             {"/login"},
	"Creando Tu Cuenta":                                    {"/login"},
	"Autenticación OAuth":                                  {"/login"},
	"Restableciendo Tu Contraseña":                         {"/login"},
	"Actualizando Tu Perfil":                               {"/my-profile"},
	"Búsqueda y Exploración de Doctores":                   {"/doctors"},
	"Accediendo al Directorio de Doctores":                 {"/doctors"},
	"Funcionalidad de Búsqueda":                            {"/doctors"},
	"Opciones de Filtrado":                                 {"/doctors"},
	"Descripción General del Perfil del Doctor":            {"/doctors"},
	"Viendo el Perfil Completo del Doctor":                 {"/doctors"},
	"Comparando Doctores":                                  {"/doctors"},
	"Reserva de Citas":                                     {"/doctors"},
	"Iniciando el Proceso de Reserva":                      {"/doctors"},
	"Paso 1: Seleccionar Fecha de Cita":                    {"/doctors"},
	"Paso 2: Seleccionar Hora de Cita":                     {"/doctors"},
	"Paso 3: Ingresa Tu Información":                       {"/doctors"},
	"Paso 4: Resumen de Cita":                              {"/doctors"},
	"Paso 5: Pago y Confirmación":                          {"/my-appointments"},
	"Confirmación de Reserva":                              {"/my-appointments"},
	"Gestión de Citas":                                     {"/my-appointments"},
	"Accediendo Tus Citas":                                 {"/my-appointments"},
	"Estado de Cita":                                       {"/my-appointments"},
	"Detalles de Cita":                                     {"/my-appointments"},
	"Reprogramando una Cita":                               {"/my-appointments"},
	"Cancelando una Cita":                                  {"/my-appointments"},
	"Recordatorios de Cita":                                {"/my-appointments"},
	"Caso de Uso 1: Reservando Tu Primera Cita":            {"/doctors", "/my-appointments"},
	"Caso de Uso 2: Reprogramando una Cita":                {"/my-appointments"},
	"Caso de Uso 3: Encontrando un Especialista Asequible": {"/doctors"},
	"Caso de Uso 5: Visualizando Historial de Citas":       {"/my-appointments"},
	"Cuenta y Autenticación":                               {"/login"},
	"Doctores y Citas":                                     {"/doctors", "/my-appointments"},
	"Pagos y Honorarios":                                   {"/my-appointments"},
	"Soporte por Chat":                                     {"/contact"},
	"Soporte y Chat":                                       {"/contact"},
	"Recursos Adicionales":                                 {"/contact"},
	"Obtener Más Ayuda":                                    {"/contact"},
}

// presentRAGAnswer keeps the old string-only contract for existing callers.
func presentRAGAnswer(raw string, idx *rag.Index, lang string) string {
	text, _, _ := presentRAGAnswerMeta(raw, idx, lang)
	return text
}

// presentRAGAnswerMeta returns the rendered text plus structured sources/links
// so clients do not need to parse the text footer.
func presentRAGAnswerMeta(raw string, idx *rag.Index, lang string) (string, []SourceRef, []LinkRef) {
	es := strings.HasPrefix(lang, "es")
	text := rag.StripCitations(raw)
	cited := rag.CitedChunks(raw, idx)
	if len(cited) == 0 {
		return text, nil, nil
	}

	var sourceTexts []string
	var sources []SourceRef
	var links []LinkRef
	seenSource := make(map[string]bool, len(cited))
	seenRoute := make(map[string]bool, 2)

	for _, ch := range cited {
		label := fmt.Sprintf(`%s — "%s"`, sourceDoc(ch.Doc, es), ch.Section)
		if es {
			label = fmt.Sprintf("%s — «%s»", sourceDoc(ch.Doc, es), ch.Section)
		}
		sourceKey := ch.Doc + "\x00" + ch.Section
		if !seenSource[sourceKey] {
			seenSource[sourceKey] = true
			sourceTexts = append(sourceTexts, label)
			sources = append(sources, SourceRef{
				Doc:     ch.Doc,
				Section: ch.Section,
				Label:   label,
			})
		}
		for _, route := range sectionRoutes[ch.Section] {
			if seenRoute[route] {
				continue
			}
			p, ok := pages[route]
			if !ok {
				continue
			}
			seenRoute[route] = true
			linkLabel := p.labelEN
			if es {
				linkLabel = p.labelES
			}
			links = append(links, LinkRef{
				Route: p.route,
				Label: linkLabel,
			})
		}
	}

	var b strings.Builder
	b.WriteString(text)
	if es {
		b.WriteString("\n\nFuente: ")
	} else {
		b.WriteString("\n\nSource: ")
	}
	b.WriteString(strings.Join(sourceTexts, "; "))

	if len(links) > 0 {
		linkTexts := make([]string, 0, len(links))
		for _, l := range links {
			linkTexts = append(linkTexts, fmt.Sprintf("[%s](%s)", l.Label, l.Route))
		}
		if es {
			b.WriteString("\n\nIr a: ")
		} else {
			b.WriteString("\n\nGo to: ")
		}
		b.WriteString(strings.Join(linkTexts, " · "))
	}

	return b.String(), sources, links
}

func sourceDoc(doc string, es bool) string {
	switch doc {
	case "user_manual":
		if es {
			return "Manual de usuario"
		}
		return "User Manual"
	case "manual_de_usuario":
		if es {
			return "Manual de usuario (español)"
		}
		return "Spanish User Manual"
	default:
		return doc
	}
}
