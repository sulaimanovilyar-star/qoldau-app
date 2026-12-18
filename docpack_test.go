package main

import (
	"fmt"
	"testing"
)

// Пакет документов — по списку отдела сбора документов (Iliyar, 2026-12-18): 10 обязательных у всех;
// удостоверения мамы и папы — если студенту нет 18 лет; справка из школы и табель — если ещё учится в школе;
// удостоверение личности, перевод аттестата, HSK/IELTS, прописка кандаса, свидетельство о рождении — необязательные.
func TestDocPackage(t *testing.T) {
	_, emp := setupTeam(t)
	docs := emp["docs"]
	req := func(sid int64) map[string]bool {
		out := map[string]bool{}
		for _, k := range student(docs, sid)["required"].([]any) {
			out[k.(string)] = true
		}
		return out
	}
	base := []string{"b0", "b2", "b4", "b5", "b6", "b7", "b8", "b12", "b13", "b17"}
	adult := num(docs.ok("POST", "/api/students", map[string]any{"name": "Взрослый Студент", "phone": "+7 700 000 10 01"})["id"])
	r := req(adult)
	for _, k := range base {
		if !r[k] {
			t.Errorf("обязательный %s не в списке: %v", k, r)
		}
	}
	for _, k := range []string{"b1", "b3", "b9", "b10", "b11", "b14", "b15", "b16"} {
		if r[k] {
			t.Errorf("у взрослого %s не должен быть обязательным", k)
		}
	}
	if len(r) != len(base) {
		t.Fatalf("обязательных у взрослого: %d %v", len(r), r)
	}
	// нет 18 лет и ещё учится в школе: + удостоверения мамы и папы, + справка из школы и табель
	young := num(docs.ok("POST", "/api/students", map[string]any{"name": "Школьник Студент", "phone": "+7 700 000 10 02", "minor": true, "school": true, "kandas": true})["id"])
	r = req(young)
	for _, k := range []string{"b10", "b11", "b16"} {
		if !r[k] {
			t.Errorf("школьнику до 18 нужен %s: %v", k, r)
		}
	}
	if r["b15"] || r["b14"] || len(r) != len(base)+3 {
		t.Fatalf("школьнику до 18: %v", r)
	}
	// галочку «ещё учится в школе» можно снять в карточке
	docs.ok("PATCH", fmt.Sprintf("/api/students/%d", young), map[string]any{"school": false})
	if req(young)["b16"] {
		t.Fatal("справка из школы осталась обязательной после снятия галочки")
	}
	// угадывание по имени файла при импорте в «Документы»
	for name, want := range map[string]string{"Флюорография Иванов.pdf": "b4", "табель 11 класс.pdf": "b16", "CV Иванов.pdf": "b17", "Справка из школы.jpg": "b16"} {
		if got := guessSlot(name); got != want {
			t.Errorf("%q → %q, ожидали %q", name, got, want)
		}
	}
}
