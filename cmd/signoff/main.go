package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/BETAER-08/signoff/internal/gen"
	"github.com/BETAER-08/signoff/internal/problems"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/seedgen"
	"github.com/BETAER-08/signoff/internal/stats"
	"github.com/BETAER-08/signoff/internal/store"
	"github.com/BETAER-08/signoff/internal/web"
)

const usage = `signoff — AI 코드 검수 저지 (LGTM 누르기 전에)

사용법:
  signoff gen     [-seeds seeds] [-out problems] [-variants 3] [-max-defects 3] [-clean-ratio 0.2] [-seed 42] [-workers N] [-timeout 20s] [-v]
  signoff seedgen -topic "LRU cache" [-out seeds] [-model claude-opus-5-5] [-timeout 20s]
  signoff serve   [-addr 127.0.0.1:8080] [-problems problems] [-data data/submissions.jsonl]
  signoff stats   [-problems problems] [-data data/submissions.jsonl] [-json]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "gen":
		err = cmdGen(ctx, os.Args[2:], os.Stdout)
	case "seedgen":
		err = cmdSeedgen(ctx, os.Args[2:], os.Stdout)
	case "serve":
		err = cmdServe(ctx, os.Args[2:], os.Stdout)
	case "stats":
		err = cmdStats(os.Args[2:], os.Stdout)
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, usage)
		return
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "signoff:", err)
		os.Exit(1)
	}
}

func defaultWorkers() int {
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return n
}

func cmdGen(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	seedsDir := fs.String("seeds", "seeds", "seed directory")
	outDir := fs.String("out", "problems", "output directory")
	variants := fs.Int("variants", 3, "problems per seed")
	maxDefects := fs.Int("max-defects", 3, "maximum defects per problem")
	cleanRatio := fs.Float64("clean-ratio", 0.2, "ratio of defect-free problems")
	randSeed := fs.Uint64("seed", 42, "random seed")
	workers := fs.Int("workers", defaultWorkers(), "parallel go test workers")
	timeout := fs.Duration("timeout", 20*time.Second, "go test -timeout per run")
	verbose := fs.Bool("v", false, "print every mutant")
	if err := fs.Parse(args); err != nil {
		return err
	}
	tester, err := runner.NewGoTester(*timeout)
	if err != nil {
		return err
	}
	logw := io.Discard
	if *verbose {
		logw = out
	}
	rep, err := gen.Run(ctx, gen.Options{
		SeedsDir:   *seedsDir,
		OutDir:     *outDir,
		Variants:   *variants,
		MaxDefects: *maxDefects,
		CleanRatio: *cleanRatio,
		RandSeed:   *randSeed,
		Workers:    *workers,
		Tester:     tester,
		Log:        logw,
	})
	if err != nil {
		return err
	}
	printReport(out, rep)
	return nil
}

func printReport(out io.Writer, rep gen.Report) {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SEED\tCANDIDATES\tKILLED\tBUILD-FAIL\tEQUIVALENT\tERROR\tPROBLEMS\tCLEAN\tCOMPOSE-REJECT\tSHORTFALL")
	for _, s := range rep.Seeds {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", s.Seed, s.Candidates, s.Killed, s.BuildFail, s.Equivalent, s.Errors,
			s.Compose.Problems, s.Compose.Clean, s.Compose.Rejected+s.Compose.BuildFail, s.Compose.Shortfall)
	}
	fmt.Fprintf(tw, "TOTAL\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t\n", rep.Candidates, rep.Killed, rep.BuildFail, rep.Equivalent, rep.Errors, rep.Problems, rep.Clean, rep.Rejected)
	tw.Flush()
	fmt.Fprintf(out, "\n생성 문제: %d (정상 코드 %d), 검증 통과 변이: %d, 폐기 변이: %d (컴파일 실패 %d, equivalent %d, 오류 %d), 조합 재검증 탈락: %d, 소요: %s\n",
		rep.Problems, rep.Clean, rep.Killed, rep.Discarded, rep.BuildFail, rep.Equivalent, rep.Errors, rep.Rejected, rep.Elapsed.Round(time.Second))
	keys := make([]string, 0, len(rep.KilledType))
	for k := range rep.KilledType {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, rep.KilledType[k])
	}
	fmt.Fprintf(out, "유형별 검증 통과 변이: %s\n", strings.Join(parts, " "))
}

func cmdSeedgen(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("seedgen", flag.ContinueOnError)
	topic := fs.String("topic", "", "seed topic")
	outDir := fs.String("out", "seeds", "seed output directory")
	modelName := fs.String("model", seedgen.DefaultModel, "Claude model id")
	timeout := fs.Duration("timeout", 20*time.Second, "go test -timeout for generated code")
	reqTimeout := fs.Duration("request-timeout", 15*time.Minute, "API request timeout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*topic) == "" {
		return errors.New("seedgen: -topic is required")
	}
	tester, err := runner.NewGoTester(*timeout)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, *reqTimeout)
	defer cancel()
	fmt.Fprintf(out, "생성 요청: model=%s topic=%q\n", *modelName, *topic)
	files, err := seedgen.NewAnthropic(*modelName).Generate(reqCtx, *topic)
	if err != nil {
		return err
	}
	dir, err := seedgen.Save(ctx, tester, *outDir, files)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "시드 저장: %s (go test -race 통과)\n", dir)
	return nil
}

func cmdServe(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	probDir := fs.String("problems", "problems", "problem directory")
	dataPath := fs.String("data", "data/submissions.jsonl", "submission log")
	if err := fs.Parse(args); err != nil {
		return err
	}
	repo, err := problems.Load(*probDir)
	if err != nil {
		return err
	}
	st, err := store.OpenJSONL(*dataPath)
	if err != nil {
		return err
	}
	defer st.Close()
	logger := log.New(os.Stderr, "signoff ", log.LstdFlags)
	if host, _, err := net.SplitHostPort(*addr); err == nil {
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			logger.Printf("경고: %s 는 루프백 주소가 아닙니다. 인증이 없으므로 외부 노출에 주의하세요.", *addr)
		}
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           web.New(repo, st, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "SignOff: http://%s (문제 %d개)\n", ln.Addr(), repo.Len())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutCtx)
	}
}

func cmdStats(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	probDir := fs.String("problems", "problems", "problem directory")
	dataPath := fs.String("data", "data/submissions.jsonl", "submission log")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var ids []string
	if repo, err := problems.Load(*probDir); err == nil {
		for _, p := range repo.All() {
			ids = append(ids, p.ID)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	st, err := store.OpenJSONL(*dataPath)
	if err != nil {
		return err
	}
	defer st.Close()
	subs, err := st.List()
	if err != nil {
		return err
	}
	sum := stats.Compute(subs, ids)
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(sum)
	}
	printStats(out, sum)
	return nil
}

func printStats(out io.Writer, s stats.Summary) {
	fmt.Fprintf(out, "제출 %d, AC %d (AC율 %.1f%%), 평균 점수 %.1f%%, 판정 정확도 %.1f%%\n",
		s.Submissions, s.Accepted, s.ACRate*100, s.AvgScore*100, s.VerdictAccuracy*100)
	fmt.Fprintf(out, "표시 %d, 오탐 %d (오탐율 %.1f%%), 해결 문제 %d/%d\n\n",
		s.Marks, s.FalsePositives, s.FPRate*100, s.ProblemsSolved, s.ProblemsTotal)
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TYPE\tTOTAL\tLOCATED\tDETECT\tTYPE-ACC")
	for _, t := range s.Types {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%.1f%%\t%.1f%%\n", t.Type, t.Total, t.Located, t.DetectRate*100, t.TypeAccuracy*100)
	}
	tw.Flush()
	if s.Weakest != "" {
		fmt.Fprintf(out, "\n약점 유형: %s\n", s.Weakest)
	}
}
