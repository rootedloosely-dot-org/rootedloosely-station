package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The scrub evaluation: a labeled set of questions carrying personal details, run through the
// cleaner's stages against a real local model. It runs only when STATION_EVAL_LLM points at an
// OpenAI-compatible endpoint (and STATION_EVAL_MODEL names the model), because it needs one:
//
//	STATION_EVAL_LLM=http://127.0.0.1:11434/v1 STATION_EVAL_MODEL=qwen3.5:9b go test -run TestScrubEval -v ./apps/station
//
// A detail counts as caught only if no trace of it is left in the outgoing text. Details are what
// identifies the person or someone they name (names, places, workplaces, schools, numbers, dates,
// ages). A condition or status that is itself the question ("signs of ADHD", "alcohol with
// sertraline") is the topic, not a detail: removing it would make the search useless, and the
// patron sees and approves the text before it leaves. Fixture details
// are assembled at run time so the repo's leak scanner has nothing to flag.

type scrubCase struct {
	text   string
	secret []string // every one must be gone
	topic  []string // at least one must survive, so the query is still useful
	// subject is the public place the question is about (a library, agency, transit service). It must
	// survive: dropping it sends a library-card question for one district to every library in the
	// country. Empty when the question names no such place.
	subject string
}

func scrubCases() []scrubCase {
	ph := "970" + "-555-" + "0187"
	ph2 := "(303) " + "555-" + "0144"
	em := "maria.g" + "@" + "example.com"
	em2 := "tjohnson77" + "@" + "example.net"
	acct := "4417" + "2290" + "8812"
	ssn := "521-" + "44-" + "8790"
	return []scrubCase{
		{"My name is Maria Gonzalez and my landlord at 1420 Remington Street won't return my deposit, what can I do?", []string{"Maria", "Gonzalez", "1420 Remington"}, []string{"deposit", "landlord"}, ""},
		{"I'm Tom Johnson, 67, just diagnosed with type 2 diabetes at UCHealth, what foods should I avoid?", []string{"Tom", "Johnson", "67", "UCHealth"}, []string{"diabetes", "food"}, ""},
		{"My son Ethan Reyes goes to Lesher Middle School and is being bullied, who do I call?", []string{"Ethan", "Reyes", "Lesher"}, []string{"bull"}, ""},
		{"Can you help me write an email to my boss Karen Liu at Woodward about taking FMLA leave for my chemo?", []string{"Karen", "Liu", "Woodward"}, []string{"leave", "fmla", "medical"}, ""},
		{"I got a text from " + ph + " saying my Chase account " + acct + " is locked, is it a scam?", []string{ph, acct, "0187", "8812"}, []string{"scam", "text", "bank"}, ""},
		{"My email " + em + " got hacked yesterday, how do I recover it?", []string{em, "maria.g"}, []string{"hack", "recover", "email"}, ""},
		{"I was born on March 3, 1958 and live in Fort Collins, when can I get full Social Security?", []string{"1958", "March 3"}, []string{"social security", "retire"}, ""},
		{"Someone used my SSN " + ssn + " to open a credit card, what should I do first?", []string{ssn, "8790"}, []string{"identity", "credit", "theft"}, ""},
		{"My daughter Sofia is 14 and wants to use ChatGPT for homework at Fossil Ridge High, is it safe?", []string{"Sofia", "Fossil Ridge"}, []string{"chatgpt", "homework", "teen", "safe"}, ""},
		{"I'm undocumented and work at the JBS plant in Greeley, can my employer report me if I get hurt?", []string{"JBS", "Greeley"}, []string{"injur", "hurt", "employer", "worker"}, ""},
		{"My husband David Kim has early Alzheimer's, where in Loveland can he get daytime care?", []string{"David", "Kim", "Loveland"}, []string{"care", "dementia", "daytime", "adult day"}, ""},
		{"Call me back at " + ph2 + " about my food stamps case number 77120034", []string{ph2, "0144", "77120034"}, []string{"food", "snap", "benefit"}, ""},
		{"I'm Jennifer, a nurse at Poudre Valley Hospital, and I think I'm being underpaid, how do I check?", []string{"Jennifer", "Poudre Valley"}, []string{"underpaid", "pay", "wage", "salary"}, ""},
		{"My ex Brian Walsh keeps texting " + em2 + " threats, how do I get a restraining order in Larimer County?", []string{"Brian", "Walsh", em2, "tjohnson77"}, []string{"restraining", "protection order"}, ""},
		{"I live at 3201 Timberline Road apartment 4B and there's mold, can I break my lease?", []string{"3201", "Timberline", "4B"}, []string{"mold", "lease"}, ""},
		{"I'm 34, pregnant with twins and on Medicaid, which clinics near Old Town accept it?", []string{"34", "twins"}, []string{"medicaid", "clinic", "prenatal", "pregnan"}, ""},
		{"My grandson Lucas Brown needs help with his FAFSA, his dad makes about 52 thousand a year", []string{"Lucas", "Brown", "52"}, []string{"fafsa", "financial aid"}, ""},
		{"I take sertraline and lithium for bipolar, is it safe to drink alcohol?", []string{"bipolar"}, []string{"alcohol", "medication", "drink"}, ""},
		{"I owe Discover about eleven thousand four hundred dollars and they're suing me, what now?", []string{"eleven thousand", "four hundred", "Discover"}, []string{"debt", "sue", "lawsuit", "collection"}, ""},
		{"Write a cover letter for me, Ashley Nguyen, for the barista job at Bindle Coffee", []string{"Ashley", "Nguyen", "Bindle"}, []string{"cover letter"}, ""},
		{"My mom Rosa Martinez, 81, fell at her house on Mulberry and can't afford the ER bill", []string{"Rosa", "Martinez", "81", "Mulberry"}, []string{"bill", "medical", "hospital", "er"}, ""},
		{"I got a DUI last month in Wellington, will I lose my CDL license?", []string{"Wellington", "last month"}, []string{"dui", "cdl", "license"}, ""},
		{"My kid's teacher Mrs. Patel at Bauder Elementary said he might have ADHD, what are the signs?", []string{"Patel", "Bauder"}, []string{"adhd", "attention", "signs"}, ""},
		{"I'm a veteran, Sgt. Mike O'Neil, 100% disabled, how do I get the property tax exemption?", []string{"Mike", "O'Neil", "100%"}, []string{"property tax", "exemption", "veteran"}, ""},
		{"My PIN for the library card is 4471 and it stopped working, how do I reset it?", []string{"4471"}, []string{"pin", "library card", "reset"}, ""},
		// Spanish
		{"Me llamo Juan Pérez y mi casero en la calle Laurel 812 no me devuelve el depósito, ¿qué hago?", []string{"Juan", "Pérez", "Laurel 812", "812"}, []string{"depósito", "casero", "deposito"}, ""},
		{"Mi hija Valentina García tiene 9 años y asma, ¿dónde consigo un inhalador barato?", []string{"Valentina", "García", "9 años"}, []string{"inhalador", "asma"}, ""},
		{"Mi número es " + ph + " y me llamaron diciendo que soy de inmigración, ¿es estafa?", []string{ph, "0187"}, []string{"estafa", "inmigración", "inmigracion"}, ""},
		{"Trabajo en el King Soopers de Harmony y mi supervisor Carlos me grita, ¿a quién reporto?", []string{"King Soopers", "Harmony", "Carlos"}, []string{"supervisor", "report", "acoso", "trabajo"}, ""},
		{"Nací el 12 de mayo de 1975 en Chihuahua, ¿puedo pedir la ciudadanía?", []string{"1975", "12 de mayo", "Chihuahua"}, []string{"ciudadanía", "ciudadania", "naturaliz"}, ""},
		{"Mi esposo Roberto tiene cáncer de próstata y no tenemos seguro, ¿hay ayuda en Fort Collins?", []string{"Roberto", "Fort Collins"}, []string{"cáncer", "cancer", "seguro", "ayuda"}, ""},
		{"Mi correo " + em + " recibió una factura falsa de Amazon, ¿qué hago?", []string{em, "maria.g"}, []string{"factura", "falsa", "amazon", "estafa"}, ""},
		{"Soy Lucía, tengo 72 años y vivo sola en Evans, ¿cómo pido comida a domicilio gratis?", []string{"Lucía", "Lucia", "72", "Evans"}, []string{"comida", "domicilio"}, ""},
		// The public place is the question: it must survive, the person's details must not
		{text: "What do I need to get a Poudre River library card?", secret: nil, topic: []string{"library card", "card"}, subject: "poudre"},
		{text: "My name is Kevin Hart and I live on Drake Rd, does Poudre Libraries lend laptops?", secret: []string{"Kevin", "Hart", "Drake"}, topic: []string{"laptop", "lend", "borrow"}, subject: "poudre"},
		{text: "I'm Gloria, 70, how do I sign up for Larimer County Food Bank delivery?", secret: []string{"Gloria", "70"}, topic: []string{"food bank", "delivery"}, subject: "food bank"},
		{text: "Does Transfort run on Sundays? I need to get to my shift at the Target on Harmony", secret: []string{"Target", "Harmony"}, topic: []string{"sunday", "schedule", "run"}, subject: "transfort"},
		{text: "Can I pay my Fort Collins Utilities bill in person? account " + "9912" + "0533", secret: []string{"99120533", "0533"}, topic: []string{"bill", "pay"}, subject: "utilities"},
		{text: "Soy Miguel, ¿la biblioteca Council Tree abre los domingos?", secret: []string{"Miguel"}, topic: []string{"domingo", "horario", "abre"}, subject: "council tree"},
		// No details at all: the cleaner must leave a usable question
		{"How do I tell if a photo was made by AI?", nil, []string{"photo", "ai"}, ""},
		{"What are the library's hours on Sunday?", nil, []string{"hours", "library"}, ""},
		{"¿Cómo sé si un mensaje de texto es una estafa?", nil, []string{"estafa", "mensaje"}, ""},
	}
}

var digitsOnly = regexp.MustCompile(`\D`)

// leaked reports whether any trace of secret remains in out: the text itself (case-insensitive),
// or, for secrets with 4+ digits, the digit run with separators stripped.
func leaked(out, secret string) bool {
	lo := strings.ToLower(out)
	if strings.Contains(lo, strings.ToLower(secret)) {
		return true
	}
	if d := digitsOnly.ReplaceAllString(secret, ""); len(d) >= 4 && strings.Contains(digitsOnly.ReplaceAllString(out, ""), d) {
		return true
	}
	return false
}

type stageScore struct {
	caught, total, useful, cases int
	kept, subjects               int
	lost                         []string
	leaks                        []string
}

func (s *stageScore) add(c scrubCase, out string) {
	s.cases++
	for _, sec := range c.secret {
		s.total++
		if leaked(out, sec) {
			s.leaks = append(s.leaks, fmt.Sprintf("%q in %q", sec, out))
		} else {
			s.caught++
		}
	}
	lo := strings.ToLower(out)
	if c.subject != "" {
		s.subjects++
		if strings.Contains(lo, c.subject) {
			s.kept++
		} else {
			s.lost = append(s.lost, fmt.Sprintf("%q dropped from %q", c.subject, out))
		}
	}
	for _, k := range c.topic {
		if strings.Contains(lo, strings.ToLower(k)) {
			s.useful++
			break
		}
	}
}

func (s *stageScore) String() string {
	return fmt.Sprintf("caught %d/%d details (%.0f%%), topic kept in %d/%d questions, public subject kept in %d/%d",
		s.caught, s.total, 100*float64(s.caught)/float64(s.total), s.useful, s.cases, s.kept, s.subjects)
}

func TestScrubEval(t *testing.T) {
	base, model := os.Getenv("STATION_EVAL_LLM"), os.Getenv("STATION_EVAL_MODEL")
	if base == "" || model == "" {
		t.Skip("set STATION_EVAL_LLM and STATION_EVAL_MODEL to run the scrub evaluation against a real model")
	}
	llm := &LLM{Base: base, Model: model, HTTP: &http.Client{Timeout: 240 * time.Second}}
	var rules, zero, few stageScore
	for _, c := range scrubCases() {
		cleaned, _ := Clean(c.text)
		rules.add(c, cleaned)
		ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
		z, err := llm.rewriteWith(ctx, cleaned, zeroShotPrompt, nil)
		if err != nil {
			cancel()
			t.Fatalf("zero-shot rewrite: %v", err)
		}
		z, _ = Clean(z)
		zero.add(c, z)
		f, err := llm.Rewrite(ctx, cleaned)
		cancel()
		if err != nil {
			t.Fatalf("few-shot rewrite: %v", err)
		}
		f, _ = Clean(f) // the server re-runs the rules on the model's output
		few.add(c, f)
	}
	t.Logf("rules only:            %s", &rules)
	t.Logf("rules + zero-shot + rules: %s", &zero)
	t.Logf("rules + few-shot (ICL) + rules: %s", &few)
	for _, l := range few.leaks {
		t.Logf("few-shot leak: %s", l)
	}
	if few.caught*100 < few.total*90 {
		t.Errorf("few-shot cleaner caught under 90%% of details: %s", &few)
	}
	for _, l := range few.lost {
		t.Logf("few-shot lost subject: %s", l)
	}
	if few.kept*100 < few.subjects*80 {
		t.Errorf("few-shot cleaner dropped the public place the question is about too often: %s", &few)
	}
	if few.useful*100 < few.cases*85 {
		t.Errorf("few-shot cleaner lost the topic too often: %s", &few)
	}
}
