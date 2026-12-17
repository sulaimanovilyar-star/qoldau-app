//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Значение «от сети» (AC) читается из вывода powercfg одинаково на русской и английской Windows:
// берём предпоследнее 0x-значение (последнее — «от батарей», DC). Текст не разбираем.
func TestParsePowerAC(t *testing.T) {
	en := `Power Scheme GUID: 381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)
  Subgroup GUID: 238c9fa8-0aad-41ed-83f4-97be242c8f20  (Sleep)
    Power Setting GUID: 29f6c1db-86da-48c5-9fdb-f2b67b1f44da  (Sleep after)
      GUID Alias: STANDBYIDLE
      Minimum Possible Setting: 0x00000000
      Maximum Possible Setting: 0xffffffff
      Possible Settings increment: 0x00000001
      Possible Settings units: Seconds
      Current AC Power Setting Index: 0x0000012c
      Current DC Power Setting Index: 0x0000003c`
	if v, ok := parsePowerAC(en); !ok || v != 0x12c {
		t.Fatalf("английский вывод: получили %d (ok=%v), ждали 300", v, ok)
	}

	ru := `Схема управления питанием: 381b4222-f694-41f0-9685-ff5bb260df2e  (Сбалансированная)
      Минимально возможное значение: 0x00000000
      Максимально возможное значение: 0xffffffff
      Шаг приращения: 0x00000001
      Текущий индекс настройки питания от сети: 0x00000258
      Текущий индекс настройки питания от батарей: 0x0000003c`
	if v, ok := parsePowerAC(ru); !ok || v != 0x258 {
		t.Fatalf("русский вывод: получили %d (ok=%v), ждали 600", v, ok)
	}

	// действие «закрыть крышку»: только AC и DC в 0x (возможные значения идут как «000/001…»)
	lid := `      Possible Setting Index: 000
      Possible Setting Friendly Name: Take no action
      Possible Setting Index: 001
      Possible Setting Friendly Name: Sleep
      Current AC Power Setting Index: 0x00000001
      Current DC Power Setting Index: 0x00000000`
	if v, ok := parsePowerAC(lid); !ok || v != 1 {
		t.Fatalf("крышка: получили %d (ok=%v), ждали 1", v, ok)
	}

	if _, ok := parsePowerAC("нет значений"); ok {
		t.Fatal("пустой вывод не должен давать значение")
	}
}

// Команды powercfg: выключение сна «от сети» и возврат прежних значений.
func TestPowercfgArgs(t *testing.T) {
	dis := powercfgDisableArgs()
	flat := ""
	for _, a := range dis {
		flat += strings.Join(a, " ") + "\n"
	}
	for _, want := range []string{"standby-timeout-ac 0", "hibernate-timeout-ac 0", "SUB_BUTTONS LIDACTION 0", "/setactive SCHEME_CURRENT"} {
		if !strings.Contains(flat, want) {
			t.Fatalf("в выключении сна нет %q:\n%s", want, flat)
		}
	}

	res := powercfgRestoreArgs(kioskSleep{Standby: 300, Hibernate: 600, Lid: 1})
	rf := ""
	for _, a := range res {
		rf += strings.Join(a, " ") + "\n"
	}
	for _, want := range []string{"SUB_SLEEP STANDBYIDLE 300", "SUB_SLEEP HIBERNATEIDLE 600", "SUB_BUTTONS LIDACTION 1", "/setactive SCHEME_CURRENT"} {
		if !strings.Contains(rf, want) {
			t.Fatalf("в возврате настроек нет %q:\n%s", want, rf)
		}
	}
}

// Прежние настройки сна сохраняются в kiosk.json, переживают saveKioskState и не отдаются в окно.
func TestKioskPowerState(t *testing.T) {
	pf := t.TempDir()
	t.Setenv("ProgramW6432", pf)
	if err := os.MkdirAll(filepath.Join(pf, "Qoldau"), 0o755); err != nil {
		t.Fatal(err)
	}

	writeKioskState(kioskState{Locked: true, Changed: nowKiosk(), Power: &kioskSleep{Saved: true, Standby: 300, Hibernate: 600, Lid: 1}})
	s := loadKioskState()
	if s.Power == nil || !s.Power.Saved || s.Power.Standby != 300 || s.Power.Hibernate != 600 || s.Power.Lid != 1 {
		t.Fatalf("настройки сна не сохранились: %+v", s.Power)
	}

	// отметка о блокировке меняется, прежний сон не теряется
	saveKioskState(false)
	s = loadKioskState()
	if s.Locked {
		t.Fatal("блокировка должна быть снята")
	}
	if s.Power == nil || s.Power.Standby != 300 {
		t.Fatalf("saveKioskState потеряла настройки сна: %+v", s.Power)
	}

	// окну внутренние настройки сна не уходят
	if kioskInfo().Power != nil {
		t.Fatal("kioskInfo не должна отдавать Power")
	}

	// снятие блокировки очищает сохранённый сон
	writeKioskState(kioskState{Locked: false, Changed: nowKiosk()})
	if loadKioskState().Power != nil {
		t.Fatal("после очистки Power должен быть пустым")
	}
}
