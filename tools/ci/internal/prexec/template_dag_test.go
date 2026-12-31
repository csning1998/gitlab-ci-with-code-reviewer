package prexec

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v4"
)

var templateExprRE = regexp.MustCompile(`\$\[\[\s*[^\]]+\s*\]\]`)

type ciJobNeed struct {
	Job       string `yaml:"job"`
	Optional  *bool  `yaml:"optional"`
	Artifacts *bool  `yaml:"artifacts"`
}

type ciJobContract struct {
	Stage                 string
	NeedsPresent          bool
	Needs                 []ciJobNeed
	HasTopLevelPullPolicy bool
	PullPolicy            []string
	Interruptible         *bool
	Variables             map[string]string
	Cache                 []ciCacheContract
	Image                 string
	BeforeScript          []string
	Script                []string
}

type ciCacheContract struct {
	Key    any
	Paths  []string
	Policy string
}

func (c *ciJobContract) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content)-1; i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		switch key {
		case "stage":
			c.Stage = val.Value
		case "needs":
			c.NeedsPresent = true
			if err := decodeNeeds(val, &c.Needs); err != nil {
				return err
			}
		case "pull_policy":
			c.HasTopLevelPullPolicy = true
		case "interruptible":
			var b bool
			if err := val.Decode(&b); err == nil {
				c.Interruptible = &b
			}
		case "variables":
			_ = val.Decode(&c.Variables)
		case "cache":
			if err := decodeCaches(val, &c.Cache); err != nil {
				return err
			}
		case "image":
			c.Image, c.PullPolicy = decodeImage(val)
		case "before_script":
			c.BeforeScript = decodeStringOrList(val)
		case "script":
			c.Script = decodeStringOrList(val)
		}
	}
	return nil
}

func decodeNeeds(node *yaml.Node, out *[]ciJobNeed) error {
	if node.Kind != yaml.SequenceNode {
		return nil
	}
	for _, elem := range node.Content {
		if elem.Kind == yaml.ScalarNode {
			*out = append(*out, ciJobNeed{Job: elem.Value})
			continue
		}
		var n ciJobNeed
		if err := elem.Decode(&n); err != nil {
			return err
		}
		*out = append(*out, n)
	}
	return nil
}

func decodeStringOrList(node *yaml.Node) []string {
	if node.Kind == yaml.ScalarNode {
		return []string{node.Value}
	}
	var list []string
	if err := node.Decode(&list); err == nil {
		return list
	}
	return nil
}

func decodeCaches(node *yaml.Node, out *[]ciCacheContract) error {
	var rawNodes []*yaml.Node
	switch node.Kind {
	case yaml.MappingNode:
		rawNodes = []*yaml.Node{node}
	case yaml.SequenceNode:
		rawNodes = node.Content
	default:
		return nil
	}
	for _, m := range rawNodes {
		var entry struct {
			Key    any      `yaml:"key"`
			Paths  []string `yaml:"paths"`
			Policy string   `yaml:"policy"`
		}
		if err := m.Decode(&entry); err != nil {
			return err
		}
		*out = append(*out, ciCacheContract{
			Key:    entry.Key,
			Paths:  entry.Paths,
			Policy: entry.Policy,
		})
	}
	return nil
}

func decodeImage(node *yaml.Node) (string, []string) {
	if node.Kind == yaml.ScalarNode {
		return node.Value, nil
	}
	if node.Kind != yaml.MappingNode {
		return "", nil
	}
	var name string
	var policy []string
	for i := 0; i < len(node.Content)-1; i += 2 {
		switch node.Content[i].Value {
		case "name":
			name = node.Content[i+1].Value
		case "pull_policy":
			policy = decodeStringOrList(node.Content[i+1])
		}
	}
	return name, policy
}

func loadCIJobs(t *testing.T, relPath string) map[string]ciJobContract {
	t.Helper()
	fullPath := filepath.Join("..", "..", "..", "..", relPath)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", fullPath, err)
	}
	sanitized := templateExprRE.ReplaceAllString(string(raw), "placeholder")
	dec := yaml.NewDecoder(bytes.NewReader([]byte(sanitized)))

	jobs := make(map[string]ciJobContract)
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("decode %q error = %v", relPath, err)
		}
		decodeCIJobsDoc(t, relPath, &doc, jobs)
	}
	return jobs
}

func decodeCIJobsDoc(t *testing.T, relPath string, doc *yaml.Node, jobs map[string]ciJobContract) {
	t.Helper()
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || hasMappingKey(root, "spec") {
		return
	}
	for i := 0; i < len(root.Content)-1; i += 2 {
		name := root.Content[i].Value
		if isReservedCIKey(name) {
			continue
		}
		var job ciJobContract
		if err := root.Content[i+1].Decode(&job); err != nil {
			t.Fatalf("decode job %q in %q error = %v", name, relPath, err)
		}
		jobs[name] = job
	}
}

func hasMappingKey(m *yaml.Node, target string) bool {
	for i := 0; i < len(m.Content)-1; i += 2 {
		if m.Content[i].Value == target {
			return true
		}
	}
	return false
}

func isReservedCIKey(name string) bool {
	switch name {
	case "stages", "workflow", "include", "variables", "default":
		return true
	default:
		return false
	}
}

func assertNeedsOmitted(t *testing.T, file, jobName string, jobs map[string]ciJobContract) {
	t.Helper()
	job, ok := jobs[jobName]
	if !ok {
		t.Fatalf("%s missing job %q", file, jobName)
	}
	if job.NeedsPresent {
		t.Errorf("%s %q must omit needs:, got %+v", file, jobName, job.Needs)
	}
}

func assertNeedsExactPusherNoArtifacts(t *testing.T, file, jobName string, jobs map[string]ciJobContract) {
	t.Helper()
	job, ok := jobs[jobName]
	if !ok {
		t.Fatalf("%s missing job %q", file, jobName)
	}
	if len(job.Needs) != 1 {
		t.Fatalf("%s %q needs = %+v, want single fmt:prepare-pusher optional without artifacts", file, jobName, job.Needs)
	}
	n := job.Needs[0]
	if n.Job != "fmt:prepare-pusher" {
		t.Errorf("%s %q needs[0].job = %q, want %q", file, jobName, n.Job, "fmt:prepare-pusher")
	}
	if n.Optional == nil || !*n.Optional {
		t.Errorf("%s %q needs[0].optional must be true", file, jobName)
	}
	if n.Artifacts == nil || *n.Artifacts {
		t.Errorf("%s %q needs[0].artifacts must be false", file, jobName)
	}
}

func TestCoreTemplateDAGContracts(t *testing.T) {
	tfModJobs := loadCIJobs(t, "templates/iac-terraform-module.yml")
	coreJobs := loadCIJobs(t, "templates/core.yml")
	autoTagJobs := loadCIJobs(t, "templates/auto-tag.yml")
	rootJobs := loadCIJobs(t, ".gitlab-ci.yml")

	t.Run("release and sonar gates wait for all prior stages", func(t *testing.T) {
		assertNeedsOmitted(t, "templates/iac-terraform-module.yml", "deploy:terraform-module-placeholder", tfModJobs)
		assertNeedsOmitted(t, "templates/core.yml", "security:sonarqube", coreJobs)
		assertNeedsOmitted(t, ".gitlab-ci.yml", "publish-catalog", rootJobs)
	})

	t.Run("fast lint and metadata jobs run without artifacts from prepare-pusher", func(t *testing.T) {
		for _, jobName := range []string{"misc:mr-gate", "misc:mr-labeler", "lint:commit"} {
			assertNeedsExactPusherNoArtifacts(t, "templates/core.yml", jobName, coreJobs)
		}
	})

	t.Run("auto-tag verify-token runs in lint stage immediately after optional prepare-pusher", func(t *testing.T) {
		job, ok := autoTagJobs["auto-tag:verify-token"]
		if !ok {
			t.Fatal("templates/auto-tag.yml missing job \"auto-tag:verify-token\"")
		}
		if job.Stage != "lint" {
			t.Errorf("auto-tag:verify-token stage = %q, want %q", job.Stage, "lint")
		}
		assertNeedsExactPusherNoArtifacts(t, "templates/auto-tag.yml", "auto-tag:verify-token", autoTagJobs)
	})

	t.Run("self-hosting edge image jobs override pull_policy to always", func(t *testing.T) {
		edgeConsumers := []string{
			"fmt:prepare-pusher",
			"misc:mr-gate",
			"misc:mr-labeler",
			"lint:commit",
			"review:code",
			"auto-tag",
			"auto-tag:verify-token",
		}
		for _, jobName := range edgeConsumers {
			assertEdgeImagePullPolicyAlways(t, jobName, rootJobs)
		}
	})
}

func assertEdgeImagePullPolicyAlways(t *testing.T, jobName string, rootJobs map[string]ciJobContract) {
	t.Helper()
	job, ok := rootJobs[jobName]
	if !ok {
		t.Errorf(".gitlab-ci.yml missing :edge override job %q", jobName)
		return
	}
	if job.HasTopLevelPullPolicy {
		t.Errorf(".gitlab-ci.yml %q must nest pull_policy under image:, not at job root", jobName)
	}
	if job.Image == "" {
		t.Errorf(".gitlab-ci.yml %q must set image.name when overriding image.pull_policy", jobName)
	}
	if len(job.PullPolicy) != 1 || job.PullPolicy[0] != "always" {
		t.Errorf(".gitlab-ci.yml %q image.pull_policy = %v, want [\"always\"]", jobName, job.PullPolicy)
	}
}
