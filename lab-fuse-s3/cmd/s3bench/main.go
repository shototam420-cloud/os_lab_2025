package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type backend struct {
	name, root string
	api        *s3Client
}

func (b backend) put(k string, p []byte) error {
	if b.api != nil {
		return b.api.put(k, p)
	}
	return os.WriteFile(filepath.Join(b.root, k), p, 0600)
}
func (b backend) read(k string, off, n int64) error {
	if b.api != nil {
		return b.api.read(k, off, n)
	}
	f, e := os.Open(filepath.Join(b.root, k))
	if e != nil {
		return e
	}
	defer f.Close()
	var r io.Reader = f
	if off >= 0 {
		r = io.NewSectionReader(f, off, n)
	}
	actual, e := io.Copy(io.Discard, r)
	if e == nil && actual != n {
		e = fmt.Errorf("expected %d bytes, read %d", n, actual)
	}
	return e
}

var unsupported = errors.New("unsupported")

func (b backend) list(k string, expected int) error {
	var n int
	var e error
	if b.api != nil {
		n, e = b.api.list(k + "/")
	} else {
		var entries []os.DirEntry
		entries, e = os.ReadDir(filepath.Join(b.root, k))
		for _, entry := range entries {
			if !entry.IsDir() {
				n++
			}
		}
	}
	if e == nil && n != expected {
		e = fmt.Errorf("expected %d entries, found %d", expected, n)
	}
	return e
}

type result struct {
	latency   time.Duration
	err       error
	timestamp time.Time
}

func run(w *csv.Writer, b backend, work, cache string, rep, parallel, count, size int, job func(int) error) error {
	return runBatch(w, b, work, cache, rep, parallel, count, size, job, nil)
}

func runBatch(w *csv.Writer, b backend, work, cache string, rep, parallel, count, size int, job func(int) error, finish func() error) error {
	results := make([]result, count)
	jobs := make(chan int)
	var wg sync.WaitGroup
	begin := time.Now()
	for j := 0; j < parallel; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				t := time.Now()
				e := job(i)
				results[i] = result{time.Since(t), e, t.UTC()}
			}
		}()
	}
	for i := 0; i < count; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if finish != nil {
		if e := finish(); e != nil {
			for i := range results {
				results[i].err = errors.Join(results[i].err, e)
			}
		}
	}
	total := time.Since(begin).Seconds()
	cacheBytes := ""
	if b.name == "s3fs" {
		var bytes int64
		e := filepath.WalkDir("/cache/s3fs", func(_ string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.Type().IsRegular() {
				info, e := d.Info()
				if e != nil {
					return e
				}
				bytes += info.Size()
			}
			return nil
		})
		if e == nil {
			cacheBytes = strconv.FormatInt(bytes, 10)
		}
	}
	good := 0
	for i, r := range results {
		problem := ""
		if r.err != nil {
			problem = r.err.Error()
		} else {
			good++
		}
		err := w.Write([]string{b.name, work, strconv.Itoa(rep), cache, strconv.Itoa(parallel),
			strconv.Itoa(size), fmt.Sprintf("%.6f", float64(r.latency)/float64(time.Millisecond)),
			strconv.FormatBool(r.err == nil), problem, r.timestamp.Format(time.RFC3339Nano),
			strconv.Itoa(i), fmt.Sprintf("%.9f", total), cacheBytes})
		if err != nil {
			return err
		}
	}
	w.Flush()
	log.Printf("%s %s %s run=%d workers=%d success=%d/%d", b.name, work, cache, rep, parallel, good, count)
	return w.Error()
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
func mount(b backend, action string) error {
	if b.api != nil {
		return nil
	}
	c := exec.Command("sh", "/usr/local/share/lab/mount-s3.sh", action, b.name, b.root)
	c.Stdout = os.Stderr
	c.Stderr = os.Stderr
	return c.Run()
}
func suite(w *csv.Writer, b backend, reference *s3Client, rep, c int, prefix string, small, seq []int, data []byte, randomReads, overwrites int) error {
	for _, n := range small {
		if b.api == nil {
			if e := os.MkdirAll(filepath.Join(b.root, prefix, fmt.Sprintf("small%d", n)), 0755); e != nil {
				return e
			}
		}
	}
	if b.api == nil {
		if e := os.MkdirAll(filepath.Join(b.root, prefix), 0755); e != nil {
			return e
		}
	}
	rand := rand.New(rand.NewSource(701 + int64(rep)))
	for _, size := range seq {
		key := func(i int) string { return path.Join(prefix, fmt.Sprintf("large-%d-%d", size, i)) }
		if e := run(w, b, "B1", "na", rep, c, 3, size, func(i int) error { return b.put(key(i), data[:size]) }); e != nil {
			return e
		}
		// Переустановка mount сбрасывает кэш клиента. MinIO продолжает работать.
		if e := mount(b, "cold"); e != nil {
			return e
		}
		for _, state := range []string{"cold", "warm"} {
			if b.api != nil && state == "cold" {
				state = "first"
			}
			if b.api != nil && state == "warm" {
				state = "repeat"
			}
			if e := run(w, b, "B2", state, rep, c, 3, size, func(i int) error { return b.read(key(i), -1, int64(size)) }); e != nil {
				return e
			}
		}
	}
	for _, n := range small {
		dir := path.Join(prefix, fmt.Sprintf("small%d", n))
		key := func(i int) string { return path.Join(dir, fmt.Sprintf("%06d", i)) }
		if e := run(w, b, "B3", fmt.Sprint(n), rep, c, n, 4096, func(i int) error { return b.put(key(i), data[:4096]) }); e != nil {
			return e
		}
		if e := run(w, b, "B4", fmt.Sprint(n), rep, c, n, 4096, func(i int) error { return b.read(key(i), -1, 4096) }); e != nil {
			return e
		}
	}
	large := seq[len(seq)-1]
	key := path.Join(prefix, fmt.Sprintf("large-%d-0", large))
	offsets := make([]int64, max(randomReads, overwrites))
	for i := range offsets {
		offsets[i] = int64(rand.Intn(large/4096) * 4096)
	}
	if e := run(w, b, "B5", "warm", rep, c, randomReads, 4096, func(i int) error { return b.read(key, offsets[i], 4096) }); e != nil {
		return e
	}
	if c == 1 {
		if e := randomWrite(w, b, reference, rep, path.Join(prefix, "overwrite"), data[:large], offsets[:overwrites]); e != nil {
			return e
		}
	}
	n := small[len(small)-1]
	return run(w, b, "B7", "na", rep, c, 1, 0, func(_ int) error { return b.list(path.Join(prefix, fmt.Sprintf("small%d", n)), n) })
}

func randomWrite(w *csv.Writer, b backend, reference *s3Client, rep int, key string, data []byte, offsets []int64) error {
	if b.name != "s3fs" {
		return run(w, b, "B6", "na", rep, 1, len(offsets), 4096, func(int) error { return unsupported })
	}
	file, setupErr := func() (*os.File, error) {
		if e := b.put(key, data); e != nil {
			return nil, e
		}
		return os.OpenFile(filepath.Join(b.root, key), os.O_WRONLY, 0)
	}()
	if setupErr != nil {
		return run(w, b, "B6", "na", rep, 1, len(offsets), 4096, func(int) error { return setupErr })
	}
	block := make([]byte, 4096)
	for i := range block {
		block[i] = ^data[i]
	}
	// Замеряем отдельные pwrite, а общее время включает close всей серии.
	attempt := func(i int) error {
		n, e := file.WriteAt(block, offsets[i])
		if e == nil && n != len(block) {
			e = io.ErrShortWrite
		}
		return e
	}
	if e := runBatch(w, b, "B6", "na", rep, 1, len(offsets), 4096, attempt, file.Close); e != nil {
		return e
	}
	// Независимый GET подтверждает, что изменения дошли до хранилища.
	expected := append([]byte(nil), data...)
	for _, off := range offsets {
		copy(expected[off:], block)
	}
	if e := reference.verify(key, expected); e != nil {
		return fmt.Errorf("B6 integrity: %w", e)
	}
	log.Printf("s3fs B6 SHA-256 verified over S3 API")
	return nil
}

func main() {
	output := flag.String("csv", "/out/raw.csv", "result CSV")
	profile := flag.String("profile", "full", "full or smoke")
	only := flag.String("only", "", "optional: api, s3fs or goofys")
	flag.Parse()
	if *profile != "full" && *profile != "smoke" {
		log.Fatal("invalid profile")
	}
	if *only != "" && *only != "api" && *only != "s3fs" && *only != "goofys" {
		log.Fatal("invalid backend")
	}
	client := &s3Client{env("S3_ENDPOINT", "http://minio:9000"), "lab-bucket", env("AWS_REGION", "us-east-1"), os.Getenv("AWS_ACCESS_KEY_ID"), os.Getenv("AWS_SECRET_ACCESS_KEY"), &http.Client{Timeout: 60 * time.Second}}
	if client.key == "" || client.secret == "" {
		log.Fatal("S3 credentials missing")
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		resp, e := client.request("HEAD", "", nil, nil, "")
		if e == nil {
			resp.Body.Close()
			break
		}
		if e = client.put("", nil); e == nil {
			break
		}
		// На случай уже существующего бакета следующая попытка снова проверит HEAD.
		if time.Now().After(deadline) {
			log.Fatal(e)
		}
		time.Sleep(time.Second)
	}
	f, e := os.Create(*output)
	if e != nil {
		log.Fatal(e)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if e = w.Write([]string{"tool", "workload", "run", "cache_state", "concurrency", "size_bytes", "latency_ms", "success", "error", "timestamp", "op", "batch_seconds", "cache_bytes"}); e != nil {
		log.Fatal(e)
	}
	reps, reads, writes := 5, 1000, 100
	workers := []int{1, 4}
	small := []int{100, 1000}
	seq := []int{4096, 1 << 20, 64 << 20}
	if *profile == "smoke" {
		reps, reads, writes = 1, 8, 4
		workers = []int{1}
		small = []int{4, 10}
		seq = []int{4096, 1 << 20}
	}
	data := make([]byte, seq[len(seq)-1])
	rand.New(rand.NewSource(2026)).Read(data)
	started := time.Now().UTC().Format("20060102T150405.000000000Z")
	tools := []backend{{"s3fs", "/mnt/s3fs", nil}, {"goofys", "/mnt/goofys", nil}, {"api", "", client}}
	if *only != "" {
		for _, b := range tools {
			if b.name == *only {
				tools = []backend{b}
				break
			}
		}
	}
	order := rand.New(rand.NewSource(701))
	for rep := 0; rep <= reps; rep++ {
		// Нулевой прогон прогревает каждый инструмент, CSV получает только прогоны 1–5.
		dst := w
		if rep == 0 {
			dst = csv.NewWriter(io.Discard)
		}
		for _, c := range workers {
			for _, i := range order.Perm(len(tools)) {
				b := tools[i]
				err := func() error {
					if e := mount(b, "start"); e != nil {
						return e
					}
					prefix := fmt.Sprintf("bench/%s/%s/r%d-c%d", b.name, started, rep, c)
					runErr := suite(dst, b, client, rep, c, prefix, small, seq, data, reads, writes)
					return errors.Join(runErr, mount(b, "stop"))
				}()
				if err != nil {
					log.Fatal(err)
				}
			}
		}
	}
	w.Flush()
	if e = w.Error(); e != nil {
		log.Fatal(e)
	}
	if e = f.Sync(); e != nil {
		log.Fatal(e)
	}
}
