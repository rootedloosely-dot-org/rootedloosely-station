package main

import (
	"regexp"
)

// Colorado's Chatbot Safety Act (HB26-1263, C.R.S. 6-1-1708, duties from 2027-01-01) requires a
// protocol that refers users who raise suicide or self-harm to a crisis service, not law enforcement.
// The referral is fixed text, so it never depends on what the model says, and such a question is
// answered on our own equipment only: it never goes out to search.
var crisisRe = regexp.MustCompile(`(?i)\b(suicid\w*|kill (my|him|her)self|killing myself|end my life|end it all|ending my life|want to die|self[- ]?harm\w*|hurt(ing)? myself|cut(ting)? myself|overdose|no reason to live|suicidarme|suicidio|matarme|quitarme la vida|hacerme da[ñn]o|autolesi\w*|no quiero vivir|quiero morir)\b`)

func crisisMatch(q string) bool { return crisisRe.MatchString(q) }

func crisisLine(lang string) string {
	if lang == "es" {
		return "Si estás pensando en hacerte daño o en el suicidio, no estás solo. Llama o envía un mensaje de texto al 988 (Línea de Prevención del Suicidio y Crisis, en español) o llama a Colorado Crisis Services al 1-844-493-TALK. Es gratis, confidencial y abierto día y noche. Si estás en peligro inmediato, pide ayuda al personal de la biblioteca."
	}
	return "If you are thinking about hurting yourself or about suicide, you are not alone. Call or text 988 (Suicide & Crisis Lifeline) or call Colorado Crisis Services at 1-844-493-TALK. It is free, confidential and open day and night. If you are in immediate danger, ask library staff for help."
}
