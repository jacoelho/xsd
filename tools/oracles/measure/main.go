// Command measure runs tools/oracles/run.sh on the corpus cases the
// observation contract covers, as corpus.Case.Measured selects them, and
// rewrites their rows in tests/oracles.
//
// Usage, from the repository root:
//
//	go run ./tools/oracles/measure [-j N] [-cache DIR] [-again] [case-id...]
//	go run ./tools/oracles/measure -build
//
// Without case IDs it measures every such case and rewrites every
// observation file and the profile. With case IDs it replaces only those
// cases' rows and keeps the profile, whose image digest and provider versions
// the run must match.
//
// With -build, which takes no other argument, it builds the oracle image, tags
// it xsd-oracles:local, prints its ID and measures nothing: run.sh builds the
// image that way, so the image has one recipe.
//
// It builds the oracle image once and runs every phase against private tags of
// that image ID, one per concurrent run, so a concurrent rebuild of the tag
// cannot change providers mid-run and an interrupted run's container can be
// found and removed. A rebuild yields a new image ID even from unchanged
// inputs, so the image is identified by the digest of its inputs, every file
// git tracks under tools/oracles outside this command, and is built from a
// context holding exactly those files. Every run of a case mounts the deepest
// directory containing every file the case declares. Each run's output is
// cached under a key covering that digest, the run arguments and the bytes of
// every file under the mounted directory, so an interrupted measurement
// resumes where it stopped and a measurement of unchanged inputs starts no
// container.
//
// An error verdict is a phase's observation, cached like any other, once a run
// reported it while no other slot ran a case. A run beside other slots can
// owe its error verdict to their load, so that output is not cached and its
// case is measured again, alone, after the others. Load from outside the
// measurement is not told apart: an error verdict it causes in a run alone is
// recorded and cached. With -again the measurement first removes the cached
// runs of the cases it measures, so every phase of them runs and the cache
// holds that run afterwards. An empty -cache directory measures again too, but
// leaves the default cache as it was. Every run
// has run.sh's default time limit and its memory limit, which are image inputs
// and so part of the digest; the measurement passes run.sh no setting from its
// caller's environment. The runs of -j slots may together hold -j times that
// memory limit.
package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/jacoelho/xsd/internal/corpus"
)

// runTimeout bounds one run.sh invocation: four providers, each bounded by
// run.sh's own per-validator limit, plus container start.
const runTimeout = 15 * time.Minute

// dockerCleanupTimeout bounds each docker command that removes a container or
// tag, and the wait for an interrupted run's I/O.
const dockerCleanupTimeout = 30 * time.Second

// dockerForce makes docker rm remove a running container and docker rmi remove
// a tag whose image a container still uses.
const dockerForce = "--force"

// oracleSettingPrefix begins the name of every variable run.sh reads from its
// environment.
const oracleSettingPrefix = "XSD_ORACLE"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "measure:", err)
		os.Exit(1)
	}
}

// imageDir holds the image inputs, relative to the repository root.
const imageDir = "tools/oracles"

// buildMode is the argument that selects the image build. It is a mode, not a
// flag of the measurement, so no measurement flag can accompany it.
const buildMode = "-build"

// run parses argv and either builds the image or measures the selected cases.
func run(argv []string) error {
	if len(argv) > 0 && argv[0] == buildMode {
		if len(argv) > 1 {
			return fmt.Errorf("%s takes no other argument, got %q", buildMode, argv[1:])
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return printImage(ctx)
	}
	flags := flag.NewFlagSet("measure", flag.ContinueOnError)
	jobs := flags.Int("j", 6, "concurrent run.sh invocations")
	cacheDir := flags.String("cache", "", "run output cache (default: the user cache directory)")
	again := flags.Bool("again", false, "run every phase of the measured cases, replacing their cached runs")
	if err := flags.Parse(argv); err != nil {
		return err
	}
	if *jobs < 1 {
		return errors.New("-j must be at least 1")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return measure(ctx, flags.Args(), *jobs, *cacheDir, *again)
}

// measure measures the cases ids name, or every measured case when there are
// none, again as measurer.again defines. It removes the slot tags on every
// exit after tagging them, and reports a removal failure after the
// measurement's own error.
func measure(ctx context.Context, ids []string, jobs int, cacheDir string, again bool) (err error) {
	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		return err
	}
	cases, all, err := selectCases(&inv, ids)
	if err != nil {
		return err
	}
	cache, err := cachePath(cacheDir)
	if err != nil {
		return err
	}
	inputs, err := readImageInputs(ctx, imageDir)
	if err != nil {
		return err
	}
	digest := imageDigest(inputs)
	imageID, err := buildImage(ctx, imageDir, inputs)
	if err != nil {
		return err
	}
	slots, err := tagSlots(ctx, imageID, jobs)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, untagSlots(ctx, slots)) }()
	m := &measurer{digest: digest, cache: cache, again: again}
	results, err := m.measureAll(ctx, slots, cases)
	if err != nil {
		return err
	}
	return record(&inv, results, all, digest, time.Now().UTC().Format(time.DateOnly))
}

// record writes results as observation rows. With all set it also writes the
// profile of the measurement, dated date; otherwise it keeps the rows of
// unmeasured cases and the profile they share.
func record(inv *corpus.Inventory, results map[string]caseResult, all bool, digest, date string) error { //nolint:revive // all selects between a full and a partial rewrite, a single decision.
	versions, err := providerVersions(results)
	if err != nil {
		return err
	}
	if all {
		profile := corpus.Profile{Providers: versions, Date: date, Image: digest}
		return write(inv, results, nil, &profile)
	}
	kept, err := unmeasuredRows(inv, results, digest, versions)
	if err != nil {
		return err
	}
	return write(inv, results, kept, nil)
}

// imageInput is one file of the oracle image's build context: its path as git
// lists it and its bytes.
type imageInput struct {
	path string
	data []byte
}

// readImageInputs reads every file git tracks under dir except this command's
// own directory, so untracked scratch files can neither change the digest nor
// enter the image.
func readImageInputs(ctx context.Context, dir string) ([]imageInput, error) {
	out, err := exec.CommandContext(ctx, "git", "ls-files", "-z", "--", dir).Output() //nolint:gosec // dir is the fixed tools/oracles path.
	if err != nil {
		return nil, fmt.Errorf("git ls-files %s: %w", dir, err)
	}
	own := dir + "/measure/"
	var inputs []imageInput
	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if name == "" || strings.HasPrefix(name, own) {
			continue
		}
		in, err := readImageInput(name)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, in)
	}
	return inputs, nil
}

func readImageInput(name string) (imageInput, error) {
	info, err := os.Lstat(filepath.FromSlash(name))
	if err != nil {
		return imageInput{}, err
	}
	if !info.Mode().IsRegular() {
		return imageInput{}, fmt.Errorf("image input %s is not a regular file", name)
	}
	data, err := os.ReadFile(filepath.FromSlash(name))
	if err != nil {
		return imageInput{}, err
	}
	return imageInput{path: name, data: data}, nil
}

func imageDigest(inputs []imageInput) string {
	h := sha256.New()
	for _, in := range inputs {
		writeField(h, in.path)
		writeField(h, string(in.data))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// contextFileMode is the mode of every build context file. One fixed mode keeps
// the image a function of the paths and bytes imageDigest covers; it is
// executable so scripts run whatever their checkout mode.
const contextFileMode = 0o755

// buildContext returns a tar archive of inputs with paths relative to dir, the
// build context docker reads from standard input.
func buildContext(dir string, inputs []imageInput) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, in := range inputs {
		name, ok := strings.CutPrefix(in.path, dir+"/")
		if !ok {
			return nil, fmt.Errorf("image input %s is outside %s", in.path, dir)
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: contextFileMode, Size: int64(len(in.data))}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(in.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func cachePath(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "xsd-oracles-measure"), nil
}

// selectCases returns the measured cases named by ids, or every measured case
// when ids is empty, and whether the selection is every measured case.
func selectCases(inv *corpus.Inventory, ids []string) ([]*corpus.Case, bool, error) {
	byID := make(map[string]*corpus.Case)
	var measured []*corpus.Case
	for i := range inv.Cases {
		c := &inv.Cases[i]
		if c.Measured() {
			byID[c.ID] = c
			measured = append(measured, c)
		}
	}
	if len(ids) == 0 {
		return measured, true, nil
	}
	selected := make([]*corpus.Case, 0, len(ids))
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		c, ok := byID[id]
		if !ok {
			return nil, false, fmt.Errorf("%q is not a measured case", id)
		}
		selected = append(selected, c)
	}
	return selected, len(selected) == len(measured), nil
}

// printImage builds the image and prints its ID.
func printImage(ctx context.Context) error {
	inputs, err := readImageInputs(ctx, imageDir)
	if err != nil {
		return err
	}
	imageID, err := buildImage(ctx, imageDir, inputs)
	if err != nil {
		return err
	}
	_, err = fmt.Println(imageID)
	return err
}

// imageTag is the tag every build of the oracle image carries.
const imageTag = "xsd-oracles:local"

// buildImage builds the image from exactly inputs, sent as the build context
// on standard input, tags it imageTag and returns its ID.
func buildImage(ctx context.Context, dir string, inputs []imageInput) (string, error) {
	buildCtx, err := buildContext(dir, inputs)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "docker", "build", "--quiet", "--tag", imageTag, "-")
	cmd.Stdin = bytes.NewReader(buildCtx)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker build: %w: %s", err, stderr.String())
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// tagSlots gives imageID one private tag per concurrent run. A container
// started from a slot's tag reports that tag as its image, so an interrupted
// run's container can be found and removed without touching any other
// container of the image.
func tagSlots(ctx context.Context, imageID string, n int) ([]string, error) {
	nonce := make([]byte, 6)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	slots := make([]string, n)
	for i := range slots {
		slots[i] = fmt.Sprintf("xsd-oracles-measure:%x-%d", nonce, i)
		//nolint:gosec // The image ID comes from docker build and the tag is generated here.
		if out, err := exec.CommandContext(ctx, "docker", "tag", imageID, slots[i]).CombinedOutput(); err != nil {
			return nil, errors.Join(fmt.Errorf("docker tag %s: %w: %s", slots[i], err, out), untagSlots(ctx, slots[:i]))
		}
	}
	return slots, nil
}

// untagSlots removes the slot tags. It also runs after an interrupt, so it
// ignores ctx's cancellation.
func untagSlots(ctx context.Context, slots []string) error {
	if len(slots) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dockerCleanupTimeout)
	defer cancel()
	//nolint:gosec // The tags are generated by tagSlots.
	if out, err := exec.CommandContext(ctx, "docker", append([]string{"rmi", dockerForce}, slots...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("docker rmi --force %s: %w: %s", strings.Join(slots, " "), err, out)
	}
	return nil
}

// removeContainers force-removes every container, running or only created,
// started from the slot tag image. It runs once the run's context is done, so
// it ignores ctx's cancellation.
func removeContainers(ctx context.Context, image string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dockerCleanupTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "ps", "--all", "--no-trunc", "--format", "{{.ID}}\t{{.Image}}").Output()
	if err != nil {
		return fmt.Errorf("docker ps: %w", err)
	}
	var ids []string
	for line := range strings.Lines(string(out)) {
		id, img, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if img == image {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	//nolint:gosec // The IDs come from docker ps.
	if out, err := exec.CommandContext(ctx, "docker", append([]string{"rm", dockerForce}, ids...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("docker rm %s: %w: %s", strings.Join(ids, " "), err, out)
	}
	return nil
}

type measurer struct {
	digest string
	cache  string
	files  fileDigests
	// again makes measureAll remove the cached runs of its cases before it
	// measures them.
	again bool
}

// caseResult is the rows of one case and the provider versions its runs
// reported.
type caseResult struct {
	versions map[corpus.Provider]string
	rows     []corpus.Row
	errored  bool
}

// measureAll measures cases with one concurrent run per slot, after
// forgetting their cached runs when m.again is set, and fails if any case
// failed. It stops starting cases on interrupt or after the first
// failure; runs already started finish, and every failure is reported.
func (m *measurer) measureAll(ctx context.Context, slots []string, cases []*corpus.Case) (map[string]caseResult, error) {
	if m.again {
		if err := m.forget(cases); err != nil {
			return nil, err
		}
	}
	col := &collector{results: make(map[string]caseResult, len(cases)), total: len(cases)}
	scheduling, stopScheduling := context.WithCancel(ctx)
	defer stopScheduling()
	queue := make(chan *corpus.Case)
	var wg sync.WaitGroup
	for _, slot := range slots {
		t := turn{slot: slot, alone: len(slots) == 1}
		wg.Go(func() {
			for c := range queue {
				m.measureScheduled(ctx, scheduling, stopScheduling, t, c, col)
			}
		})
	}
	enqueue(scheduling, queue, cases)
	close(queue)
	wg.Wait()
	col.reportProgress()
	if err := errors.Join(append(col.failures, ctx.Err())...); err != nil {
		return nil, err
	}
	return m.retryErrors(ctx, turn{slot: slots[0], alone: true}, cases, col.results)
}

// turn is one case's use of a slot. alone reports that no other slot runs a
// case meanwhile, so the measurement's own load cannot make a provider fail.
type turn struct {
	slot  string
	alone bool
}

// observes reports whether run is its phase's observation, which the cache
// keeps: it holds no error verdict, or none the load of another slot can have
// caused.
func (t turn) observes(run phaseRun) bool {
	return t.alone || !run.errored
}

// measureScheduled measures c unless scheduling has stopped, and stops it if
// c fails. A case queued as scheduling stopped is skipped.
func (m *measurer) measureScheduled(ctx, scheduling context.Context, stopScheduling context.CancelFunc, t turn, c *corpus.Case, col *collector) {
	if scheduling.Err() != nil {
		return
	}
	res, err := m.measureCase(ctx, t, c)
	if err != nil {
		stopScheduling()
	}
	col.add(c, res, err)
}

func enqueue(scheduling context.Context, queue chan<- *corpus.Case, cases []*corpus.Case) {
	for _, c := range cases {
		select {
		case queue <- c:
		case <-scheduling.Done():
			return
		}
	}
}

// collector gathers the workers' case results and reports progress.
type collector struct {
	results  map[string]caseResult
	failures []error
	total    int
	printed  int
	mu       sync.Mutex
}

func (col *collector) add(c *corpus.Case, res caseResult, err error) {
	col.mu.Lock()
	defer col.mu.Unlock()
	if err != nil {
		col.failures = append(col.failures, fmt.Errorf("%s: %w", c.ID, err))
	} else {
		col.results[c.ID] = res
	}
	if done := col.done(); done%100 == 0 || done == col.total {
		col.printProgress(done)
	}
}

// reportProgress prints the count of measured cases unless the last progress
// line already shows it, as it does not after a failure stops scheduling.
func (col *collector) reportProgress() {
	col.mu.Lock()
	defer col.mu.Unlock()
	if done := col.done(); done != col.printed {
		col.printProgress(done)
	}
}

func (col *collector) done() int {
	return len(col.results) + len(col.failures)
}

func (col *collector) printProgress(done int) {
	fmt.Fprintf(os.Stderr, "measured %d/%d cases\n", done, col.total)
	col.printed = done
}

// retryErrors measures again, one at a time, every case with an error
// verdict. It runs the phases whose error verdict a run beside other slots
// reported and reads every other phase from the cache.
func (m *measurer) retryErrors(ctx context.Context, t turn, cases []*corpus.Case, results map[string]caseResult) (map[string]caseResult, error) {
	for _, c := range cases {
		if !results[c.ID].errored {
			continue
		}
		res, err := m.measureCase(ctx, t, c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		results[c.ID] = res
	}
	return results, nil
}

// phase is one run of a case: the schema phase, which has no instance, or the
// phase of one instance.
type phase struct {
	name     string
	instance string
}

// phases returns the runs of c in the order a measurement makes them: the
// schema phase, then the phase of each instance. A case without a schema has
// none.
func phases(c *corpus.Case) []phase {
	if c.Schema == nil {
		return nil
	}
	runs := make([]phase, 0, 1+len(c.Instances))
	runs = append(runs, phase{name: corpus.SchemaPhase})
	for _, inst := range c.Instances {
		runs = append(runs, phase{name: inst.TestName, instance: inst.File})
	}
	return runs
}

// measureCase measures the phases of c: the schema phase with every provider
// and each instance phase with the providers that accepted the schema, so it
// stops after the schema phase when none did.
func (m *measurer) measureCase(ctx context.Context, t turn, c *corpus.Case) (caseResult, error) {
	res := caseResult{versions: make(map[corpus.Provider]string)}
	providers := corpus.Providers()
	for _, p := range phases(c) {
		if len(providers) == 0 {
			break
		}
		run, err := m.measurePhase(ctx, t, c, p, providers)
		if err != nil {
			return caseResult{}, err
		}
		res.add(run)
		if p.instance == "" {
			providers = corpus.InstanceProviders(run.rows)
		}
	}
	return res, nil
}

func (r *caseResult) add(run phaseRun) {
	r.rows = append(r.rows, run.rows...)
	maps.Copy(r.versions, run.versions)
	r.errored = r.errored || run.errored
}

// measurePhase returns phase p of c measured with providers, from the cache
// or a run, and caches the output of a run that t observes.
func (m *measurer) measurePhase(ctx context.Context, t turn, c *corpus.Case, p phase, providers []corpus.Provider) (phaseRun, error) {
	in, err := phaseInputs(c, p.instance)
	if err != nil {
		return phaseRun{}, err
	}
	args := in.args()
	cached, err := m.cachedRun(c, in)
	if err != nil {
		return phaseRun{}, err
	}
	out, err := os.ReadFile(cached) //nolint:gosec // The cache path is derived from a content hash.
	fresh := errors.Is(err, fs.ErrNotExist)
	switch {
	case fresh:
		out, err = runOracles(ctx, t.slot, args)
		if err != nil {
			return phaseRun{}, fmt.Errorf("phase %s: %w", p.name, err)
		}
	case err != nil:
		return phaseRun{}, fmt.Errorf("phase %s: read cache: %w", p.name, err)
	}
	run, err := parseRun(c.ID, p.name, providers, out)
	if err != nil {
		return phaseRun{}, fmt.Errorf("phase %s: %w", p.name, err)
	}
	if fresh && t.observes(run) {
		if err := writeFile(cached, out); err != nil {
			return phaseRun{}, err
		}
	}
	return run, nil
}

// cachedRun returns the cache file of the run of c on in.
func (m *measurer) cachedRun(c *corpus.Case, in runInputs) (string, error) {
	key, err := m.files.cacheKey(m.digest, c, in)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.cache, key[:2], key+".tsv"), nil
}

// forget removes the cached run of every phase of cases. A phase's key does
// not depend on the providers it is measured with, so every phase is known
// before the schema phase has run.
func (m *measurer) forget(cases []*corpus.Case) error {
	for _, c := range cases {
		for _, p := range phases(c) {
			if err := m.forgetPhase(c, p); err != nil {
				return fmt.Errorf("%s: %w", c.ID, err)
			}
		}
	}
	return nil
}

func (m *measurer) forgetPhase(c *corpus.Case, p phase) error {
	in, err := phaseInputs(c, p.instance)
	if err != nil {
		return err
	}
	cached, err := m.cachedRun(c, in)
	if err != nil {
		return err
	}
	if err := os.Remove(cached); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// runInputs is the files of one phase run: the case's schema documents in
// manifest order and, for an instance phase, the instance. root is the
// directory run.sh mounts, which measure passes as --root and which every
// phase of a case shares.
type runInputs struct {
	instance string
	root     string
	schemas  []string
}

func phaseInputs(c *corpus.Case, instance string) (runInputs, error) {
	in := runInputs{schemas: make([]string, 0, len(c.Schema.Documents))}
	for _, doc := range c.Schema.Documents {
		in.schemas = append(in.schemas, filepath.Join("tests", doc.File))
	}
	if instance != "" {
		in.instance = filepath.Join("tests", instance)
	}
	root, err := mountRoot(c)
	if err != nil {
		return runInputs{}, err
	}
	in.root = root
	return in, nil
}

// mountRoot returns the deepest directory containing every file c declares,
// so the providers, which read only the mounted directory, see every schema
// root, dependency and instance of the case. Each file's directory is resolved
// through symlinks and the file's own name is kept, as run.sh does.
func mountRoot(c *corpus.Case) (string, error) {
	var root string
	for _, file := range c.DeclaredFiles() {
		abs, err := filepath.Abs(filepath.Join("tests", filepath.FromSlash(file)))
		if err != nil {
			return "", err
		}
		dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
		if err != nil {
			return "", err
		}
		if root == "" {
			root = dir
			continue
		}
		for !within(root, dir) {
			root = filepath.Dir(root)
		}
	}
	if root == string(filepath.Separator) {
		return "", errors.New("case files share no directory narrower than /")
	}
	return root, nil
}

func within(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// args returns the run.sh arguments: the mounted root, every schema document
// after the first as a --schema option, then the first, then the instance.
func (in runInputs) args() []string {
	args := []string{"--root", in.root}
	for _, doc := range in.schemas[1:] {
		args = append(args, "--schema", doc)
	}
	args = append(args, in.schemas[0])
	if in.instance != "" {
		args = append(args, in.instance)
	}
	return args
}

// fileDigests memoises the content digest of each file by absolute path, so
// overlapping mount roots read a file once per run.
type fileDigests struct {
	digests map[string][sha256.Size]byte
	mu      sync.Mutex
}

func (d *fileDigests) of(abs string) ([sha256.Size]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if sum, ok := d.digests[abs]; ok {
		return sum, nil
	}
	data, err := os.ReadFile(abs) //nolint:gosec // Names are inventory paths under tests.
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if d.digests == nil {
		d.digests = make(map[string][sha256.Size]byte)
	}
	sum := sha256.Sum256(data)
	d.digests[abs] = sum
	return sum, nil
}

// cacheKey covers the image digest, the case, the run arguments and the bytes
// of every regular file under the mount root, since the providers read the
// whole mounted directory and nothing outside it. The root enters the key
// relative to the working directory, so checkouts at different paths share
// cached runs.
func (d *fileDigests) cacheKey(digest string, c *corpus.Case, in runInputs) (string, error) {
	h := sha256.New()
	writeField(h, digest)
	writeField(h, c.ID)
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if wd, err = filepath.EvalSymlinks(wd); err != nil {
		return "", err
	}
	relRoot, err := filepath.Rel(wd, in.root)
	if err != nil {
		return "", err
	}
	keyed := in
	keyed.root = filepath.ToSlash(relRoot)
	for _, a := range keyed.args() {
		writeField(h, a)
	}
	if err := d.writeTree(h, in.root); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (d *fileDigests) writeTree(h hash.Hash, root string) error {
	return filepath.WalkDir(root, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return err
		}
		return d.write(h, filepath.ToSlash(rel), abs)
	})
}

func (d *fileDigests) write(h hash.Hash, label, abs string) error {
	sum, err := d.of(abs)
	if err != nil {
		return err
	}
	writeField(h, label)
	writeField(h, string(sum[:]))
	return nil
}

func writeField(h hash.Hash, s string) {
	h.Write(fmt.Appendf(nil, "%d:%s,", len(s), s))
}

// runOracles runs run.sh on the slot tag image. On timeout or interrupt the
// run.sh process, which execs the docker CLI, is killed, and once it has exited
// the slot's container is removed: the container outlives the CLI, since its
// init process ignores the signals the CLI forwards. Removing it once the CLI
// has exited means the CLI cannot create a container after the removal looked.
// A run that never started has no container to remove.
//
// run.sh inherits none of the caller's settings: a verdict must depend on
// nothing the cache key leaves out.
func runOracles(ctx context.Context, slot string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tools/oracles/run.sh", args...) //nolint:gosec // Arguments are inventory paths.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, oracleSettingPrefix) })
	cmd.Env = append(cmd.Env, "XSD_ORACLES_IMAGE="+slot)
	cmd.WaitDelay = dockerCleanupTimeout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
		if cmd.Process != nil {
			err = errors.Join(err, removeContainers(ctx, slot))
		}
	}
	if err != nil {
		return nil, fmt.Errorf("run.sh %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

// phaseRun is one run.sh run read as a phase of a case: the observation rows
// of the providers the phase is measured with, the version each provider
// reported, and whether any provider reported an error verdict.
type phaseRun struct {
	versions map[corpus.Provider]string
	rows     []corpus.Row
	errored  bool
}

// parseRun reads run.sh output as phase of caseID measured with providers. The
// line of another provider is no observation of the phase and yields no row:
// a provider that did not accept the schema restates its schema verdict in an
// instance run.
func parseRun(caseID, phase string, providers []corpus.Provider, out []byte) (phaseRun, error) {
	lines, err := parseRunLines(out)
	if err != nil {
		return phaseRun{}, err
	}
	run := phaseRun{versions: make(map[corpus.Provider]string)}
	for _, line := range lines {
		if line.version != "?" {
			run.versions[line.provider] = line.version
		}
		run.errored = run.errored || line.verdict == corpus.Error
		if !slices.Contains(providers, line.provider) {
			continue
		}
		r := corpus.Row{CaseID: caseID, Phase: phase, Provider: line.provider, Verdict: line.verdict, Message: line.message}
		if err := r.Validate(); err != nil {
			return phaseRun{}, fmt.Errorf("run.sh row of %s: %w", line.provider, err)
		}
		run.rows = append(run.rows, r)
	}
	return run, nil
}

// runLine is one provider line of run.sh output.
type runLine struct {
	provider corpus.Provider
	version  string
	verdict  corpus.Verdict
	message  string
}

// parseRunLines splits run.sh output, a header and one line for each provider
// of corpus.Providers, into its provider lines.
func parseRunLines(out []byte) ([]runLine, error) {
	texts := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(texts) != 1+len(corpus.Providers()) || texts[0] != "oracle\tversion\tverdict\tmessage" {
		return nil, fmt.Errorf("unexpected run.sh output %q", out)
	}
	lines := make([]runLine, 0, len(texts)-1)
	for _, text := range texts[1:] {
		fields := strings.Split(text, "\t")
		if len(fields) != 4 {
			return nil, fmt.Errorf("run.sh row %q has %d fields, want 4", text, len(fields))
		}
		line := runLine{provider: corpus.Provider(fields[0]), version: fields[1], verdict: corpus.Verdict(fields[2]), message: fields[3]}
		switch {
		case !line.provider.Known():
			return nil, fmt.Errorf("run.sh row %q: unknown provider %q", text, line.provider)
		case slices.ContainsFunc(lines, func(prev runLine) bool { return prev.provider == line.provider }):
			return nil, fmt.Errorf("run.sh reported %s twice", line.provider)
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// providerVersions returns the one version each provider reported across
// every run. A provider whose every run failed, which run.sh reports with
// version "?", has none.
func providerVersions(results map[string]caseResult) (map[corpus.Provider]string, error) {
	versions := make(map[corpus.Provider]string)
	for id, res := range results {
		for p, v := range res.versions {
			if prev, ok := versions[p]; ok && prev != v {
				return nil, fmt.Errorf("%s reported %s version %q and %q", id, p, prev, v)
			}
			versions[p] = v
		}
	}
	return versions, nil
}

// unmeasuredRows returns the existing rows of every measured case of inv not
// in results, dropping rows of cases inv no longer holds or no longer measures.
// The
// profile they come from must name image digest and every version in versions.
// It reads the tree without writing to it, so a refused run leaves it unchanged.
func unmeasuredRows(inv *corpus.Inventory, results map[string]caseResult, digest string, versions map[corpus.Provider]string) ([]corpus.Row, error) {
	recorded, err := recordedObservations(inv)
	if err != nil {
		return nil, err
	}
	obs, err := corpus.LoadObservations(recorded, inv)
	if err != nil {
		return nil, err
	}
	if obs.Profile.Image != digest {
		return nil, fmt.Errorf("image inputs are %s in %s but %s now; measure every case", obs.Profile.Image, corpus.ProfilePath, digest)
	}
	for _, p := range corpus.Providers() {
		if v, reported := versions[p]; reported && obs.Profile.Providers[p] != v {
			return nil, fmt.Errorf("%s is %q in %s but %q now; measure every case", p, obs.Profile.Providers[p], corpus.ProfilePath, v)
		}
	}
	members := measuredCaseIDs(inv)
	return slices.DeleteFunc(obs.Rows, func(r corpus.Row) bool {
		_, remeasured := results[r.CaseID]
		return remeasured || !members[r.CaseID]
	}), nil
}

func measuredCaseIDs(inv *corpus.Inventory) map[string]bool {
	ids := make(map[string]bool, len(inv.Cases))
	for i := range inv.Cases {
		if inv.Cases[i].Measured() {
			ids[inv.Cases[i].ID] = true
		}
	}
	return ids
}

// recordedObservations returns the profile and every observation file of inv
// in memory. An observation file that does not exist, one whose shard was
// added since the last measurement, reads as an empty file: its cases have no
// rows to keep.
func recordedObservations(inv *corpus.Inventory) (fs.FS, error) {
	tree := os.DirFS("tests")
	profile, err := fs.ReadFile(tree, corpus.ProfilePath)
	if err != nil {
		return nil, err
	}
	recorded := fstest.MapFS{corpus.ProfilePath: {Data: profile}}
	for _, name := range inv.ObservationPaths() {
		data, err := fs.ReadFile(tree, name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		recorded[name] = &fstest.MapFile{Data: data}
	}
	return recorded, nil
}

// write replaces every observation file with the rows of results and kept,
// and the profile with profile unless it is nil. It renders every file before
// writing any, so a row or profile that does not validate, or a measured case
// whose rows break the measured-row rule, leaves the tree unchanged. It writes the profile last: after a failed write the earlier
// profile remains, and its image digest refuses a partial run of a new image.
func write(inv *corpus.Inventory, results map[string]caseResult, kept []corpus.Row, profile *corpus.Profile) error {
	files, profileText, err := render(inv, results, kept, profile)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := writeFile(filepath.Join("tests", filepath.FromSlash(name)), files[name]); err != nil {
			return err
		}
	}
	if profileText == nil {
		return nil
	}
	return writeFile(filepath.Join("tests", filepath.FromSlash(corpus.ProfilePath)), profileText)
}

// rowsByFile groups rows by observation file, with an entry for every
// observation file of inv.
func rowsByFile(inv *corpus.Inventory, rows []corpus.Row) (map[string][]corpus.Row, error) {
	byFile := make(map[string][]corpus.Row)
	for _, name := range inv.ObservationPaths() {
		byFile[name] = nil
	}
	for _, r := range rows {
		name, err := corpus.ObservationPath(r.CaseID)
		if err != nil {
			return nil, err
		}
		byFile[name] = append(byFile[name], r)
	}
	return byFile, nil
}

// measuredRows returns the rows of results, which obey the measured-row rule
// of corpus.Case.CheckCoverage.
func measuredRows(inv *corpus.Inventory, results map[string]caseResult) ([]corpus.Row, error) {
	var rows []corpus.Row
	for i := range inv.Cases {
		c := &inv.Cases[i]
		res, measured := results[c.ID]
		if !measured {
			continue
		}
		if err := c.CheckCoverage(res.rows); err != nil {
			return nil, err
		}
		rows = append(rows, res.rows...)
	}
	return rows, nil
}

// render returns the text of every observation file, keyed by path relative
// to the tests directory, and of the profile unless profile is nil.
func render(inv *corpus.Inventory, results map[string]caseResult, kept []corpus.Row, profile *corpus.Profile) (files map[string][]byte, profileText []byte, err error) {
	measured, err := measuredRows(inv, results)
	if err != nil {
		return nil, nil, err
	}
	byFile, err := rowsByFile(inv, append(kept, measured...))
	if err != nil {
		return nil, nil, err
	}
	files = make(map[string][]byte, len(byFile))
	for name, fileRows := range byFile {
		if files[name], err = corpus.FormatRows(name, fileRows); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if profile != nil {
		if profileText, err = corpus.FormatProfile(*profile); err != nil {
			return nil, nil, fmt.Errorf("measured profile: %w", err)
		}
	}
	return files, profileText, nil
}

func writeFile(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil { //nolint:gosec // Observation files are checked-in repository files.
		return err
	}
	return os.Rename(tmp, name)
}
