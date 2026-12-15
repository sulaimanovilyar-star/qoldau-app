package main

import (
	"fmt"
	"sync"
)

// lockKey: действия с одним студентом, договором, заявкой или авансом сотрудника выполняются строго
// по очереди. Иначе двойное (или десятикратное) нажатие проходит несколько раз: проверка «можно ли»
// у всех запросов видит старое состояние, и студент передаётся дважды, а по договору вносится больше
// его суммы. Обработчик берёт замок первой строкой и читает состояние уже под ним.
var keyLocks sync.Map // ключ → *sync.Mutex

func lockKey(kind string, id int64) func() {
	m, _ := keyLocks.LoadOrStore(fmt.Sprintf("%s%d", kind, id), &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
