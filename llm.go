package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// LLM talks to any OpenAI-compatible chat endpoint (Ollama, llama.cpp server, vLLM).
type LLM struct {
	Base  string // e.g. http://127.0.0.1:11434/v1
	Model string
	HTTP  *http.Client
}

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends messages and returns the reply text. Reasoning is turned off where the server
// understands the flag (Ollama's OpenAI endpoint does) so a walk-up patron is not left waiting.
func (l *LLM) Chat(ctx context.Context, msgs []chatMsg, temp float64) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model": l.Model, "messages": msgs, "temperature": temp, "stream": false,
		"reasoning_effort": "none",
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.Base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("model endpoint: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("model endpoint read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("model endpoint status %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message chatMsg `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("model endpoint reply is not chat JSON: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("model endpoint returned no choices")
	}
	text := strings.TrimSpace(thinkRe.ReplaceAllString(out.Choices[0].Message.Content, ""))
	if text == "" {
		return "", fmt.Errorf("model endpoint returned an empty answer")
	}
	return text, nil
}

// Ping reports whether the model endpoint answers its model list.
func (l *LLM) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(l.Base, "/")+"/models", nil)
	if err != nil {
		return err
	}
	resp, err := l.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func sysPrompt(lang string) string {
	if lang == "es" {
		return "Eres el asistente de una estación de prueba en una biblioteca pública. Responde en español, con claridad y brevedad. No tienes acceso a fuentes en vivo: si no estás seguro, dilo. No pidas datos personales. Eres una IA: nunca digas que eres una persona. Nunca digas que tus respuestas vienen de un profesional con licencia de salud, salud mental, derecho o nutrición, ni que lo sustituyen; para esos temas, sugiere un profesional o la biblioteca. No finjas amistad ni lazos emocionales."
	}
	return "You are the assistant at a public library's try-it station. Answer clearly and briefly. You have no live sources: if you are unsure, say so. Do not ask for personal details. You are an AI: never claim to be a person. Never say your answers come from, are endorsed by, or replace a licensed health-care, mental-health, legal or dietary professional; for those topics, suggest one, or the library. Do not act as a friend or encourage emotional reliance."
}

// Answer is the searchless path: the model alone, with the session's own history.
func (l *LLM) Answer(ctx context.Context, lang string, history []Msg, q string) (string, error) {
	msgs := []chatMsg{{"system", sysPrompt(lang)}}
	for _, m := range history {
		msgs = append(msgs, chatMsg{m.Role, m.Text})
	}
	msgs = append(msgs, chatMsg{"user", q})
	return l.Chat(ctx, msgs, 0.3)
}

// Grounded answers from search results only and cites them as [n].
func (l *LLM) Grounded(ctx context.Context, lang, q string, src []Source, snippets []string) (string, error) {
	var b strings.Builder
	for i, s := range src {
		fmt.Fprintf(&b, "[%d] %s\n%s\n\n", s.N, s.Title, snippets[i])
	}
	inst := "Answer the question using only the numbered sources. Cite each claim as [1], [2]. If the sources do not answer it, say so."
	if lang == "es" {
		inst = "Responde en español usando solo las fuentes numeradas. Cita cada afirmación como [1], [2]. Si las fuentes no responden, dilo."
	}
	return l.Chat(ctx, []chatMsg{
		{"system", sysPrompt(lang) + " " + inst},
		{"user", "Sources:\n" + b.String() + "Question: " + q},
	}, 0.2)
}

// Rewrite is the model half of "send cleaned": strip personal details, keep the information need.
const zeroShotPrompt = "Rewrite the user's text as a short generic web search query. Remove names, places, addresses, phone numbers, account numbers, ages, dates of birth, employers, and health, legal or financial specifics about the person. Keep the general topic. Reply with the query only, in the same language as the input."

// fewShotPrompt and fewShotExamples teach the local model by example (in-context learning). It runs
// on our own equipment: the patron's raw text never goes to an outside model before they approve it.
// The examples are deliberately unlike the evaluation set in scrubeval_test.go.
const fewShotPrompt = `You turn a library patron's message into a short, generic web search query that is safe to send to a search engine.
Remove everything that could identify the person or anyone they mention: names and nicknames, relatives, ages, dates of birth, street addresses, towns, neighbourhoods, schools, employers, workplaces, phone numbers, emails, account, case, card and PIN numbers, amounts of money, and their own diagnoses, medicines, immigration or legal status.
Also remove towns and cities, exact amounts of money, and incomes, even when the person asks about local help: search for the kind of help, not the place.
Keep the name of a public library, museum, agency, program, transit service or business when the question is about that place itself (its cards, hours, rules, prices or services): that name is the topic, not a detail about the person. Still remove a place when it only says where the person lives, works, studies or is treated.
Keep the general question so the search is still useful: when a condition, medicine or status is itself what the person is asking about, keep it as the topic.
Reply with the query only, in the language of the message. No quotes, no explanation.`

var fewShotExamples = []chatMsg{
	{"user", "Hi, I'm Dana Whitfield, 45, from Berthoud. My landlord on Elm Court wants to keep my whole security deposit for carpet cleaning. Is that legal?"},
	{"assistant", "can a landlord keep a security deposit for carpet cleaning Colorado"},
	{"user", "My dad Harold has Parkinson's and lives alone in Windsor, he keeps falling. What help is there?"},
	{"assistant", "home help options for older adults who live alone and fall"},
	{"user", "someone called from 720 555 " + "0199 saying they're from my bank and asked for my card number 5520 1189 " + "4420 1173, was that real?"},
	{"assistant", "phone call claiming to be my bank asking for card number scam"},
	{"user", "I work nights at the Walmart on College Ave and my manager Steve hasn't paid my overtime for 3 weeks"},
	{"assistant", "employer not paying overtime what to do"},
	{"user", "write me a resume, I'm Keisha Brooks, keisha.b@example.org, 8 years as a CNA at Columbine Health"},
	{"assistant", "how to write a resume for a certified nursing assistant"},
	{"user", "Mi hijo Mateo, de 7 años, tiene fiebre de 39 desde ayer, ¿lo llevo a urgencias del hospital de Loveland?"},
	{"assistant", "cuándo llevar a un niño con fiebre alta a urgencias"},
	{"user", "Soy Ana Torres, no tengo papeles y mi jefe en la lechería de Johnstown no me paga, ¿qué puedo hacer?"},
	{"assistant", "derechos de trabajadores cuando el empleador no paga el salario"},
	{"user", "My wife Priya, 58, has early Parkinson's and we live in Wellington. Where can she get physical therapy?"},
	{"assistant", "physical therapy options for early Parkinson's disease"},
	{"user", "We make about 41 thousand a year and my son Jake is starting at CSU, how much Pell Grant could he get?"},
	{"assistant", "how much Pell Grant can a student get based on family income"},
	{"user", "I'm Marcus, I live off Prospect, does the Fort Collins Museum of Discovery have free days?"},
	{"assistant", "Fort Collins Museum of Discovery free admission days"},
	{"user", "I got laid off from Otter Products last week, does the Larimer County Workforce Center help with resumes? I'm Tanya"},
	{"assistant", "Larimer County Workforce Center resume help"},
	{"user", "How do I spot a fake news article?"},
	{"assistant", "how to spot a fake news article"},
}

func (l *LLM) Rewrite(ctx context.Context, q string) (string, error) {
	return l.rewriteWith(ctx, q, fewShotPrompt, fewShotExamples)
}

func (l *LLM) rewriteWith(ctx context.Context, q, system string, examples []chatMsg) (string, error) {
	msgs := append([]chatMsg{{"system", system}}, examples...)
	return l.Chat(ctx, append(msgs, chatMsg{"user", q}), 0)
}

func httpClient() *http.Client { return &http.Client{Timeout: 180 * time.Second} }
