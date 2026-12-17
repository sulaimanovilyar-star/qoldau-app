package main

import "time"

// «В сети» и «был в сети» в списке «Сотрудники» (hUsers). users.last_seen обновляется не чаще раза в
// минуту при обычном запросе сотрудника (auth.go sessionUserWhy). Окно сотрудника обращается к серверу
// каждые несколько секунд, пока открыто, поэтому окна в 90 секунд достаточно, чтобы показать «программа
// открыта сейчас». Под учёткой сотрудника (as_by) отметка не обновляется: это действует директор.
const presenceWindow = 90 * time.Second

// presenceOnline: сотрудник «в сети», если его программа обращалась к серверу недавно.
func presenceOnline(lastSeen string) bool {
	if lastSeen == "" {
		return false
	}
	t := parseTS(lastSeen)
	return !t.IsZero() && now().Sub(t) < presenceWindow
}
