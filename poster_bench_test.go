package main

// Бенчмарки прогона собранного бинарника: сколько стоит обработка N заявок
// при каждом из форматов записи ответов.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/server"
	"poster/internal/utils"
)

const (
	reqName   = "requests"        // каталог заявок во временном каталоге прогона
	resName   = "responses"       // каталог ответов: бинарник создаёт его соседним с заявками
	binName   = "poster-bench"    // имя собранного бинарника
	workers   = 4                 // фиксировано: при разном -workers прогоны несопоставимы
	jsonlName = "responses.jsonl" // общий файл формата -jsonl
)

// format описывает режим записи ответов: суффикс имени бенчмарка, флаг, режим
// и расширение файла на диске.
type format struct {
	suffix string
	flag   string
	mask   config.Format
	ext    string
}

var formats = []format{
	{suffix: "json", flag: "-json", mask: config.FormatJSON, ext: ".json"},
	{suffix: "pb", flag: "-pb", mask: config.FormatPB, ext: ".pb"},
	{suffix: "jsonl", flag: "-jsonl", mask: config.FormatJSONL, ext: ".jsonl"},
}

// counts — числа заявок в прогоне.
var counts = []int{1, 1_000, 10_000}

// BenchmarkRun измеряет стоимость обработки заявок: прогон собранного бинарника
// на каждое сочетание числа заявок и флага формата.
//
// Бинарник, сервер и заявки готовятся один раз на весь прогон. Замер идёт по
// процессу целиком, включая старт рантайма и инициализацию, — для CLI это часть
// цены прогона.
//
// Подтесты вида BenchmarkRun/1/json и BenchmarkRun/10000/pb повторяют прогон одного
// сочетания: так замеряется отдельный режим без прогона остальных.
func BenchmarkRun(b *testing.B) {
	bin := filepath.Join(b.TempDir(), binName)

	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	if err != nil {
		b.Fatalf("сборка: %v: %s", err, truncate(string(out)))
	}

	srv, _ := server.Duration(500 * time.Microsecond)
	defer srv.Close()

	dir := b.TempDir()

	for _, count := range counts {
		err := utils.MakeFilesInDir(dir, 4*consts.KB, count)
		if err != nil {
			b.Fatal(err)
		}

		for _, f := range formats {
			b.Run(strconv.Itoa(count)+"/"+f.suffix, func(b *testing.B) {
				run(b, bin, srv.URL, dir, f, count)
			})
		}
	}
}

// run повторяет один прогон бинарника над одной директорией заявок.
func run(b *testing.B, bin, url, dir string, f format, count int) {
	// Каталог ответов бинарник создаёт соседним с каталогом заявок и всегда под
	// неизменным именем, поэтому путь берётся от того же родителя.
	res := filepath.Join(filepath.Dir(dir), resName)

	b.SetBytes(int64(count) * 4 * consts.KB)
	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		// Каталог ответов чистый на каждую итерацию: имена .json и .pb не пересекаются,
		// и без очистки следующий режим насчитал бы файлы предыдущего.
		if err := os.RemoveAll(res); err != nil {
			b.Fatalf("очистка %s: %v", res, err)
		}

		out, err := exec.Command(
			bin,
			"-url", url,
			"-req", dir,
			f.flag,
			"-workers", strconv.Itoa(workers),
		).CombinedOutput()
		if err != nil {
			b.Fatalf("прогон: %v: %s", err, truncate(string(out)))
		}

		check(b, string(out), res, f, count)
	}
}

// check сверяет отчёт прогона с ожиданиями: бинарник обязан обработать все заявки
// и оставить на диске ответы выбранного формата. Без этой проверки бенчмарк проходил
// бы и на прогоне, где ни одна заявка не ушла.
func check(b *testing.B, out, res string, f format, count int) {
	b.Helper()

	// «ИТОГО: Успешно 1 | Ошибок 0 | Обработано 1 из 1»
	processed := afterNumber(out, "Обработано")
	if processed != count {
		b.Fatalf("обработано %d заявок, ожидалось %d: %s", processed, count, truncate(out))
	}

	if f.mask == config.FormatJSONL {
		// Все ответы складываются в один общий файл.
		info, err := os.Stat(filepath.Join(res, jsonlName))
		if err != nil {
			b.Fatalf("общий файл: %v", err)
		}
		if info.Size() == 0 {
			b.Fatalf("общий файл %s пуст", jsonlName)
		}
		return
	}

	entries, err := os.ReadDir(res)
	if err != nil {
		b.Fatal(err)
	}
	if len(entries) != count {
		b.Fatalf("на диске %d ответов, ожидалось %d", len(entries), count)
	}
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return strings.EqualFold(filepath.Ext(e.Name()), f.ext)
	}) {
		b.Fatalf("среди ответов нет %s", f.ext)
	}
}

// afterNumber возвращает число, стоящее после слова word в s.
//
// Слово ищется во всём выводе, а не в начале строки: прогресс-бар перед итогом
// стирает строку (ESC[2K CR) и не переводит строку, поэтому итог прилипает к
// последней строке бара.
func afterNumber(s, word string) int {
	_, rest, found := strings.Cut(s, word)
	if !found {
		return -1
	}

	// Цифры берутся до первого нецифрового байта: дальше идёт «из <всего>», и
	// разбирать всю остаточную строку нельзя.
	digits := strings.TrimLeft(rest, " ")

	end := 0
	for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
		end++
	}
	if end == 0 {
		return -1
	}

	n, err := strconv.Atoi(digits[:end])
	if err != nil {
		return -1
	}

	return n
}

// truncate оставляет в сообщении строку ограниченной длины.
func truncate(s string) string {
	const limit = 500

	if len(s) <= limit {
		return s
	}

	return s[:limit] + "…"
}
