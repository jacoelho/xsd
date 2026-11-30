// Command measure runs tools/oracles/run.sh on the corpus cases the
// observation contract covers, as corpus.Case.Measured selects them, and
// rewrites their rows in tests/oracles.
//
// Usage, from the repository root:
//
//	go run ./tools/oracles/measure [-j N] [-cache DIR] [case-id...]
//
// Without case IDs it measures every such case and rewrites every
// observation file and the profile. With case IDs it replaces only those
// cases' rows and keeps the profile, whose image digest and provider versions
// the run must match.
//
// It builds the oracle image once and runs every phase against private tags of
// that image ID, one per concurrent run, so a concurrent rebuild of the tag
// cannot change providers mid-run and an interrupted run's container can be
// found and removed. A rebuild yields a new image ID even from unchanged
// inputs, so the image is identified by the digest of its inputs, every file
// git tracks under tools/oracles outside this command, and is built from a
// context holding exactly those files. Each run's output is cached under a
// key covering that digest, the run arguments and the bytes of every argument
// and case file, so an interrupted measurement resumes where it stopped. Runs
// that report an error verdict are not cached and are retried once, serially,
// after the parallel pass.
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

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "measure:", err)
		os.Exit(1)
	}
}

// run measures the selected cases. It removes the slot tags on every exit
// after tagging them, and reports a removal failure after the measurement's
// own error.
func run(argv []string) (err error) {
	flags := flag.NewFlagSet("measure", flag.ContinueOnError)
	jobs := flags.Int("j", 6, "concurrent run.sh invocations")
	cacheDir := flags.String("cache", "", "run output cache (default: the user cache directory)")
	if err = flags.Parse(argv); err != nil {
		return err
	}
	if *jobs < 1 {
		return errors.New("-j must be at least 1")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	inv, err := corpus.LoadInventory(os.DirFS("tests"))
	if err != nil {
		return err
	}
	cases, all, err := selectCases(&inv, flags.Args())
	if err != nil {
		return err
	}
	cache, err := cachePath(*cacheDir)
	if err != nil {
		return err
	}
	const imageDir = "tools/oracles"
	inputs, err := readImageInputs(ctx, imageDir)
	if err != nil {
		return err
	}
	digest := imageDigest(inputs)
	imageID, err := buildImage(ctx, imageDir, inputs)
	if err != nil {
		return err
	}
	slots, err := tagSlots(ctx, imageID, *jobs)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, untagSlots(ctx, slots)) }()
	m := &measurer{digest: digest, cache: cache}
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

// buildImage builds the image from exactly inputs, sent as the build context
// on standard input, and returns its ID.
func buildImage(ctx context.Context, dir string, inputs []imageInput) (string, error) {
	tag := os.Getenv("XSD_ORACLES_IMAGE")
	if tag == "" {
		tag = "xsd-oracles:local"
	}
	buildCtx, err := buildContext(dir, inputs)
	if err != nil {
		return "", err
	}
	//nolint:gosec // The tag is the caller's own image name, passed as one argument without a shell.
	cmd := exec.CommandContext(ctx, "docker", "build", "--quiet", "--tag", tag, "-")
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
}

// caseResult is the rows of one case and the provider versions its runs
// reported.
type caseResult struct {
	versions map[corpus.Provider]string
	rows     []corpus.Row
	errored  bool
}

// measureAll measures cases with one concurrent run per slot and fails if any
// case failed. It stops starting cases on interrupt or after the first
// failure; runs already started finish, and every failure is reported.
func (m *measurer) measureAll(ctx context.Context, slots []string, cases []*corpus.Case) (map[string]caseResult, error) {
	col := &collector{results: make(map[string]caseResult, len(cases)), total: len(cases)}
	scheduling, stopScheduling := context.WithCancel(ctx)
	defer stopScheduling()
	queue := make(chan *corpus.Case)
	var wg sync.WaitGroup
	for _, slot := range slots {
		wg.Go(func() {
			for c := range queue {
				m.measureScheduled(ctx, scheduling, stopScheduling, slot, c, col)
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
	return m.retryErrors(ctx, slots[0], cases, col.results)
}

// measureScheduled measures c unless scheduling has stopped, and stops it if
// c fails. A case queued as scheduling stopped is skipped.
func (m *measurer) measureScheduled(ctx, scheduling context.Context, stopScheduling context.CancelFunc, slot string, c *corpus.Case, col *collector) {
	if scheduling.Err() != nil {
		return
	}
	res, err := m.measureCase(ctx, slot, c)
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
// verdict, since concurrent load can make a provider time out.
func (m *measurer) retryErrors(ctx context.Context, slot string, cases []*corpus.Case, results map[string]caseResult) (map[string]caseResult, error) {
	for _, c := range cases {
		if !results[c.ID].errored {
			continue
		}
		res, err := m.measureCase(ctx, slot, c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		results[c.ID] = res
	}
	return results, nil
}

// measureCase runs the schema phase and then, if any provider accepted the
// schema, every instance phase. Instance rows are kept only for providers
// that accepted the schema.
func (m *measurer) measureCase(ctx context.Context, slot string, c *corpus.Case) (caseResult, error) {
	res := caseResult{versions: make(map[corpus.Provider]string)}
	if c.Schema == nil {
		return res, nil
	}
	schemaRows, err := m.measurePhase(ctx, slot, c, corpus.SchemaPhase, "", &res)
	if err != nil {
		return caseResult{}, err
	}
	res.rows = schemaRows
	accepted := corpus.InstanceProviders(schemaRows)
	if len(accepted) == 0 {
		return res, nil
	}
	for _, inst := range c.Instances {
		rows, err := m.measurePhase(ctx, slot, c, inst.TestName, inst.File, &res)
		if err != nil {
			return caseResult{}, err
		}
		res.rows = append(res.rows, slices.DeleteFunc(rows, func(r corpus.Row) bool {
			return !slices.Contains(accepted, r.Provider)
		})...)
	}
	return res, nil
}

func (m *measurer) measurePhase(ctx context.Context, slot string, c *corpus.Case, phase, instance string, res *caseResult) ([]corpus.Row, error) {
	in, err := phaseInputs(c, instance)
	if err != nil {
		return nil, err
	}
	args := in.args()
	key, err := m.files.cacheKey(m.digest, c, in)
	if err != nil {
		return nil, err
	}
	cached := filepath.Join(m.cache, key[:2], key+".tsv")
	out, err := os.ReadFile(cached) //nolint:gosec // The cache path is derived from a content hash.
	fresh := errors.Is(err, fs.ErrNotExist)
	switch {
	case fresh:
		out, err = runOracles(ctx, slot, args)
		if err != nil {
			return nil, fmt.Errorf("phase %s: %w", phase, err)
		}
	case err != nil:
		return nil, fmt.Errorf("phase %s: read cache: %w", phase, err)
	}
	rows, versions, err := parseRun(c.ID, phase, out)
	if err != nil {
		return nil, fmt.Errorf("phase %s: %w", phase, err)
	}
	switch {
	case slices.ContainsFunc(rows, func(r corpus.Row) bool { return r.Verdict == corpus.Error }):
		res.errored = true
	case fresh:
		if err := writeFile(cached, out); err != nil {
			return nil, err
		}
	}
	maps.Copy(res.versions, versions)
	return rows, nil
}

// runInputs is the files of one phase run: the case's schema documents in
// manifest order and, for an instance phase, the instance. root is the
// directory run.sh mounts, which measure passes as --root.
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
	root, err := in.mountRoot()
	if err != nil {
		return runInputs{}, err
	}
	in.root = root
	return in, nil
}

// mountRoot returns the deepest directory containing every run file: the
// directory run.sh mounts by default. Each file's directory is resolved through
// symlinks and the file's own name is kept, as run.sh does.
func (in runInputs) mountRoot() (string, error) {
	var root string
	for _, name := range in.files() {
		abs, err := filepath.Abs(name)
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
		return "", errors.New("run files share no directory narrower than /")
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

func (in runInputs) files() []string {
	if in.instance == "" {
		return in.schemas
	}
	return append(slices.Clip(in.schemas), in.instance)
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
// whole mounted directory, then the declared case files outside the root. The
// root enters the key relative to the working directory, so checkouts at
// different paths share cached runs.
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
	for _, name := range declaredOutside(c, in.root) {
		abs, err := filepath.Abs(name)
		if err != nil {
			return "", err
		}
		if err := d.write(h, filepath.ToSlash(name), abs); err != nil {
			return "", err
		}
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

// declaredOutside returns the sorted case files that are not under root.
func declaredOutside(c *corpus.Case, root string) []string {
	var outside []string
	for _, f := range c.Files {
		name := filepath.Join("tests", filepath.FromSlash(f.File))
		abs, err := filepath.Abs(name)
		if err != nil {
			abs = name
		}
		if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
			abs = filepath.Join(dir, filepath.Base(abs))
		}
		if !within(root, abs) {
			outside = append(outside, name)
		}
	}
	slices.Sort(outside)
	return slices.Compact(outside)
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
func runOracles(ctx context.Context, slot string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tools/oracles/run.sh", args...) //nolint:gosec // Arguments are inventory paths.
	cmd.Env = append(os.Environ(), "XSD_ORACLES_IMAGE="+slot, "XSD_ORACLES_SKIP_BUILD=1")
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

// parseRun converts run.sh output, a header and one row for each provider of
// corpus.Providers, into observation rows, and returns the version each
// provider reported.
func parseRun(caseID, phase string, out []byte) ([]corpus.Row, map[corpus.Provider]string, error) {
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 1+len(corpus.Providers()) || lines[0] != "oracle\tversion\tverdict\tmessage" {
		return nil, nil, fmt.Errorf("unexpected run.sh output %q", out)
	}
	rows := make([]corpus.Row, 0, len(lines)-1)
	versions := make(map[corpus.Provider]string)
	for _, line := range lines[1:] {
		r, version, err := parseRunRow(caseID, phase, line)
		if err != nil {
			return nil, nil, err
		}
		if slices.ContainsFunc(rows, func(prev corpus.Row) bool { return prev.Provider == r.Provider }) {
			return nil, nil, fmt.Errorf("run.sh reported %s twice", r.Provider)
		}
		if version != "?" {
			versions[r.Provider] = version
		}
		rows = append(rows, r)
	}
	return rows, versions, nil
}

// parseRunRow converts one provider row of run.sh output into an observation
// row and the version the provider reported.
func parseRunRow(caseID, phase, line string) (corpus.Row, string, error) {
	fields := strings.Split(line, "\t")
	if len(fields) != 4 {
		return corpus.Row{}, "", fmt.Errorf("run.sh row %q has %d fields, want 4", line, len(fields))
	}
	r := corpus.Row{CaseID: caseID, Phase: phase, Provider: corpus.Provider(fields[0]), Verdict: corpus.Verdict(fields[2]), Message: fields[3]}
	if err := r.Validate(); err != nil {
		return corpus.Row{}, "", fmt.Errorf("run.sh row %q: %w", line, err)
	}
	return r, fields[1], nil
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
