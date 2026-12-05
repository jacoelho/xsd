package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// dockerCleanupTimeout bounds each docker command that removes a container or
// tag, and the wait for an interrupted run's I/O.
const dockerCleanupTimeout = 30 * time.Second

// dockerForce makes docker rm remove a running container and docker rmi remove
// a tag whose image a container still uses.
const dockerForce = "--force"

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
