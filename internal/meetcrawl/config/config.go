package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	circlebackconfig "github.com/TheAngryPit/meetcrawl/internal/circleback/config"
	econfig "github.com/TheAngryPit/meetcrawl/internal/exportcrawl/config"
	fathomconfig "github.com/TheAngryPit/meetcrawl/internal/fathom/config"
	firefliesconfig "github.com/TheAngryPit/meetcrawl/internal/fireflies/config"
	gconfig "github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	grainconfig "github.com/TheAngryPit/meetcrawl/internal/grain/config"
	granolaconfig "github.com/TheAngryPit/meetcrawl/internal/granola/config"
	"github.com/TheAngryPit/meetcrawl/internal/index/privacy"
	krispconfig "github.com/TheAngryPit/meetcrawl/internal/krisp/config"
	pocketconfig "github.com/TheAngryPit/meetcrawl/internal/pocket/config"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	tldvconfig "github.com/TheAngryPit/meetcrawl/internal/tldv/config"
	wconfig "github.com/TheAngryPit/meetcrawl/internal/whisp/config"
	ckconfig "github.com/openclaw/crawlkit/config"
)

const (
	AppName   = "meetcrawl"
	ConfigEnv = "MEETCRAWL_CONFIG"
)

type MCPConfig struct {
	RestrictedAllowlist []string `toml:"restricted_allowlist" json:"restricted_allowlist"`
}

type CalendarConfig struct {
	FixtureDir      string `toml:"fixture_dir,omitempty" json:"fixture_dir,omitempty"`
	OAuthClientPath string `toml:"oauth_client_path,omitempty" json:"oauth_client_path,omitempty"`
	TokenPath       string `toml:"token_path,omitempty" json:"token_path,omitempty"`
}

// OpenWhisprSection holds OpenWhispr-specific settings; archive path stays whispcrawl_db.
type OpenWhisprSection struct {
	SourceDB string `toml:"source_db,omitempty" json:"source_db,omitempty"`
	CacheDir string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir   string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
}

// GMeetSection holds Google Meet / Gemini ingest settings; archive path stays gmeetcrawl_db.
type GMeetSection struct {
	CacheDir              string   `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir                string   `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	IncludePDFAttachments bool     `toml:"include_pdf_attachments,omitempty" json:"include_pdf_attachments,omitempty"`
	MeetFolderRoots       []string `toml:"meet_folder_roots,omitempty" json:"meet_folder_roots,omitempty"`
	OAuthClientPath       string   `toml:"oauth_client_path,omitempty" json:"oauth_client_path,omitempty"`
	TokenPath             string   `toml:"token_path,omitempty" json:"token_path,omitempty"`
}

// ExportFileSection holds export-file ingest settings; archive path stays exportcrawl_db.
type ExportFileSection struct {
	SourceDir    string `toml:"source_dir,omitempty" json:"source_dir,omitempty"`
	CacheDir     string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir       string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	PrivacyClass string `toml:"privacy_class,omitempty" json:"privacy_class,omitempty"`
}

// SecretsSection selects where adapter API keys are resolved (never stored in repo or archives).
type SecretsSection struct {
	Provider  string `toml:"provider,omitempty" json:"provider,omitempty"`
	OpCommand string `toml:"op_command,omitempty" json:"op_command,omitempty"`
}

// GrainSection holds Grain API ingest settings; archive path stays graincrawl_db.
type GrainSection struct {
	CacheDir string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir   string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	PATRef   string `toml:"pat_ref,omitempty" json:"pat_ref,omitempty"`
}

// GranolaSection holds Granola REST API ingest settings; archive path stays granolacrawl_db.
type GranolaSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// FirefliesSection holds Fireflies GraphQL API ingest settings; archive path stays fireflyescrawl_db.
type FirefliesSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// FathomSection holds Fathom REST API ingest settings; archive path stays fathomcrawl_db.
type FathomSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// KrispSection holds Krisp Meeting Assistant REST API ingest settings; archive path stays krispcrawl_db.
type KrispSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// CirclebackSection holds Circleback REST API ingest settings; archive path stays circlebackcrawl_db.
type CirclebackSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// TldvSection holds tl;dv REST API ingest settings; archive path stays tldvcrawl_db.
type TldvSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

// PocketSection holds Pocket public REST API ingest settings; archive path stays pocketcrawl_db.
type PocketSection struct {
	CacheDir  string `toml:"cache_dir,omitempty" json:"cache_dir,omitempty"`
	LogDir    string `toml:"log_dir,omitempty" json:"log_dir,omitempty"`
	APIKeyRef string `toml:"api_key_ref,omitempty" json:"api_key_ref,omitempty"`
}

type ZoomSection struct {
	TokenRef string `toml:"token_ref" json:"token_ref"`
	From     string `toml:"from" json:"from"`
	To       string `toml:"to" json:"to"`
}
type TeamsSection struct {
	TokenRef   string   `toml:"token_ref" json:"token_ref"`
	MeetingIDs []string `toml:"meeting_ids" json:"meeting_ids"`
}
type OtterSection struct {
	TokenRef string `toml:"token_ref" json:"token_ref"`
}
type Config struct {
	Zoom              ZoomSection       `toml:"zoom" json:"zoom"`
	Teams             TeamsSection      `toml:"teams" json:"teams"`
	Otter             OtterSection      `toml:"otter" json:"otter"`
	Version           int               `toml:"version" json:"version"`
	DBPath            string            `toml:"db_path" json:"db_path"`
	ReadsDBPath       string            `toml:"reads_db_path" json:"reads_db_path"`
	WhispcrawlDB      string            `toml:"whispcrawl_db" json:"whispcrawl_db"`
	GmeetcrawlDB      string            `toml:"gmeetcrawl_db" json:"gmeetcrawl_db"`
	ExportcrawlDB     string            `toml:"exportcrawl_db" json:"exportcrawl_db"`
	GraincrawlDB      string            `toml:"graincrawl_db" json:"graincrawl_db"`
	GranolacrawlDB    string            `toml:"granolacrawl_db" json:"granolacrawl_db"`
	FireflyescrawlDB  string            `toml:"fireflyescrawl_db" json:"fireflyescrawl_db"`
	FathomcrawlDB     string            `toml:"fathomcrawl_db" json:"fathomcrawl_db"`
	KrispcrawlDB      string            `toml:"krispcrawl_db" json:"krispcrawl_db"`
	CirclebackcrawlDB string            `toml:"circlebackcrawl_db" json:"circlebackcrawl_db"`
	TldvcrawlDB       string            `toml:"tldvcrawl_db" json:"tldvcrawl_db"`
	PocketcrawlDB     string            `toml:"pocketcrawl_db" json:"pocketcrawl_db"`
	OpenWhispr        OpenWhisprSection `toml:"openwhispr" json:"openwhispr"`
	GMeet             GMeetSection      `toml:"gmeet" json:"gmeet"`
	ExportFile        ExportFileSection `toml:"export_file" json:"export_file"`
	Grain             GrainSection      `toml:"grain" json:"grain"`
	Granola           GranolaSection    `toml:"granola" json:"granola"`
	Fireflies         FirefliesSection  `toml:"fireflies" json:"fireflies"`
	Fathom            FathomSection     `toml:"fathom" json:"fathom"`
	Krisp             KrispSection      `toml:"krisp" json:"krisp"`
	Circleback        CirclebackSection `toml:"circleback" json:"circleback"`
	Tldv              TldvSection       `toml:"tldv" json:"tldv"`
	Pocket            PocketSection     `toml:"pocket" json:"pocket"`
	Secrets           SecretsSection    `toml:"secrets" json:"secrets"`
	Privacy           privacy.Config    `toml:"privacy" json:"privacy"`
	Calendar          CalendarConfig    `toml:"calendar" json:"calendar"`
	MCP               MCPConfig         `toml:"mcp" json:"mcp"`
}

func App() ckconfig.App {
	return ckconfig.App{
		Name:         AppName,
		ConfigEnv:    ConfigEnv,
		PlatformDirs: runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux",
	}
}

func Defaults() (Config, string, error) {
	paths, err := App().DefaultPaths()
	if err != nil {
		return Config{}, "", err
	}
	whispDefaults, _, err := wconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	gmeetDefaults, _, err := gconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	exportDefaults, _, err := econfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	grainDefaults, _, err := grainconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	granolaDefaults, _, err := granolaconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	firefliesDefaults, _, err := firefliesconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	fathomDefaults, _, err := fathomconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	krispDefaults, _, err := krispconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	circlebackDefaults, _, err := circlebackconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	tldvDefaults, _, err := tldvconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	pocketDefaults, _, err := pocketconfig.Defaults()
	if err != nil {
		return Config{}, "", err
	}
	cfg := Config{
		Version:           1,
		DBPath:            paths.DBPath,
		ReadsDBPath:       filepath.Join(filepath.Dir(paths.DBPath), "reads.db"),
		WhispcrawlDB:      whispDefaults.DBPath,
		GmeetcrawlDB:      gmeetDefaults.DBPath,
		ExportcrawlDB:     exportDefaults.DBPath,
		GraincrawlDB:      grainDefaults.DBPath,
		GranolacrawlDB:    granolaDefaults.DBPath,
		FireflyescrawlDB:  firefliesDefaults.DBPath,
		FathomcrawlDB:     fathomDefaults.DBPath,
		KrispcrawlDB:      krispDefaults.DBPath,
		CirclebackcrawlDB: circlebackDefaults.DBPath,
		TldvcrawlDB:       tldvDefaults.DBPath,
		PocketcrawlDB:     pocketDefaults.DBPath,
		OpenWhispr: OpenWhisprSection{
			SourceDB: whispDefaults.SourceDB,
			CacheDir: whispDefaults.CacheDir,
			LogDir:   whispDefaults.LogDir,
		},
		GMeet: GMeetSection{
			CacheDir:        gmeetDefaults.CacheDir,
			LogDir:          gmeetDefaults.LogDir,
			MeetFolderRoots: append([]string(nil), gmeetDefaults.MeetFolderRoots...),
			OAuthClientPath: gmeetDefaults.OAuthClientPath,
			TokenPath:       gmeetDefaults.TokenPath,
		},
		ExportFile: ExportFileSection{
			CacheDir:     exportDefaults.CacheDir,
			LogDir:       exportDefaults.LogDir,
			PrivacyClass: exportDefaults.PrivacyClass,
		},
		Grain: GrainSection{
			CacheDir: grainDefaults.CacheDir,
			LogDir:   grainDefaults.LogDir,
			PATRef:   secret.AccountGrainPAT,
		},
		Granola: GranolaSection{
			CacheDir:  granolaDefaults.CacheDir,
			LogDir:    granolaDefaults.LogDir,
			APIKeyRef: secret.AccountGranolaAPIKey,
		},
		Fireflies: FirefliesSection{
			CacheDir:  firefliesDefaults.CacheDir,
			LogDir:    firefliesDefaults.LogDir,
			APIKeyRef: secret.AccountFirefliesAPIKey,
		},
		Fathom: FathomSection{
			CacheDir:  fathomDefaults.CacheDir,
			LogDir:    fathomDefaults.LogDir,
			APIKeyRef: secret.AccountFathomAPIKey,
		},
		Krisp: KrispSection{
			CacheDir:  krispDefaults.CacheDir,
			LogDir:    krispDefaults.LogDir,
			APIKeyRef: secret.AccountKrispAPIKey,
		},
		Circleback: CirclebackSection{
			CacheDir:  circlebackDefaults.CacheDir,
			LogDir:    circlebackDefaults.LogDir,
			APIKeyRef: secret.AccountCirclebackAPIKey,
		},
		Tldv: TldvSection{
			CacheDir:  tldvDefaults.CacheDir,
			LogDir:    tldvDefaults.LogDir,
			APIKeyRef: secret.AccountTldvAPIKey,
		},
		Pocket: PocketSection{
			CacheDir:  pocketDefaults.CacheDir,
			LogDir:    pocketDefaults.LogDir,
			APIKeyRef: secret.AccountPocketAPIKey,
		},
		Secrets: SecretsSection{
			Provider: secret.ProviderKeychain,
		},
	}
	return cfg, paths.ConfigPath, nil
}

func Load(configPath string) (Config, string, error) {
	cfg, defaultPath, err := Defaults()
	if err != nil {
		return Config{}, "", err
	}
	resolved, err := App().ResolveConfigPath(configPath)
	if err != nil {
		return Config{}, "", err
	}
	if resolved == "" {
		resolved = defaultPath
	}
	if _, err := os.Stat(resolved); err == nil {
		if err := ckconfig.LoadTOML(resolved, &cfg); err != nil {
			return Config{}, resolved, err
		}
	} else if !os.IsNotExist(err) {
		return Config{}, resolved, err
	}
	cfg.DBPath = ckconfig.ExpandHome(cfg.DBPath)
	cfg.ReadsDBPath = ckconfig.ExpandHome(cfg.ReadsDBPath)
	cfg.WhispcrawlDB = ckconfig.ExpandHome(cfg.WhispcrawlDB)
	cfg.GmeetcrawlDB = ckconfig.ExpandHome(cfg.GmeetcrawlDB)
	cfg.ExportcrawlDB = ckconfig.ExpandHome(cfg.ExportcrawlDB)
	cfg.GraincrawlDB = ckconfig.ExpandHome(cfg.GraincrawlDB)
	cfg.GranolacrawlDB = ckconfig.ExpandHome(cfg.GranolacrawlDB)
	cfg.FireflyescrawlDB = ckconfig.ExpandHome(cfg.FireflyescrawlDB)
	cfg.FathomcrawlDB = ckconfig.ExpandHome(cfg.FathomcrawlDB)
	cfg.KrispcrawlDB = ckconfig.ExpandHome(cfg.KrispcrawlDB)
	cfg.CirclebackcrawlDB = ckconfig.ExpandHome(cfg.CirclebackcrawlDB)
	cfg.TldvcrawlDB = ckconfig.ExpandHome(cfg.TldvcrawlDB)
	cfg.PocketcrawlDB = ckconfig.ExpandHome(cfg.PocketcrawlDB)
	cfg.OpenWhispr.SourceDB = ckconfig.ExpandHome(cfg.OpenWhispr.SourceDB)
	cfg.OpenWhispr.CacheDir = ckconfig.ExpandHome(cfg.OpenWhispr.CacheDir)
	cfg.OpenWhispr.LogDir = ckconfig.ExpandHome(cfg.OpenWhispr.LogDir)
	cfg.GMeet.CacheDir = ckconfig.ExpandHome(cfg.GMeet.CacheDir)
	cfg.GMeet.LogDir = ckconfig.ExpandHome(cfg.GMeet.LogDir)
	cfg.GMeet.OAuthClientPath = ckconfig.ExpandHome(cfg.GMeet.OAuthClientPath)
	cfg.GMeet.TokenPath = ckconfig.ExpandHome(cfg.GMeet.TokenPath)
	cfg.ExportFile.SourceDir = ckconfig.ExpandHome(cfg.ExportFile.SourceDir)
	cfg.ExportFile.CacheDir = ckconfig.ExpandHome(cfg.ExportFile.CacheDir)
	cfg.ExportFile.LogDir = ckconfig.ExpandHome(cfg.ExportFile.LogDir)
	cfg.Grain.CacheDir = ckconfig.ExpandHome(cfg.Grain.CacheDir)
	cfg.Grain.LogDir = ckconfig.ExpandHome(cfg.Grain.LogDir)
	cfg.Granola.CacheDir = ckconfig.ExpandHome(cfg.Granola.CacheDir)
	cfg.Granola.LogDir = ckconfig.ExpandHome(cfg.Granola.LogDir)
	cfg.Fireflies.CacheDir = ckconfig.ExpandHome(cfg.Fireflies.CacheDir)
	cfg.Fireflies.LogDir = ckconfig.ExpandHome(cfg.Fireflies.LogDir)
	cfg.Fathom.CacheDir = ckconfig.ExpandHome(cfg.Fathom.CacheDir)
	cfg.Fathom.LogDir = ckconfig.ExpandHome(cfg.Fathom.LogDir)
	cfg.Krisp.CacheDir = ckconfig.ExpandHome(cfg.Krisp.CacheDir)
	cfg.Krisp.LogDir = ckconfig.ExpandHome(cfg.Krisp.LogDir)
	cfg.Circleback.CacheDir = ckconfig.ExpandHome(cfg.Circleback.CacheDir)
	cfg.Circleback.LogDir = ckconfig.ExpandHome(cfg.Circleback.LogDir)
	cfg.Tldv.CacheDir = ckconfig.ExpandHome(cfg.Tldv.CacheDir)
	cfg.Tldv.LogDir = ckconfig.ExpandHome(cfg.Tldv.LogDir)
	cfg.Pocket.CacheDir = ckconfig.ExpandHome(cfg.Pocket.CacheDir)
	cfg.Pocket.LogDir = ckconfig.ExpandHome(cfg.Pocket.LogDir)
	cfg.Calendar.FixtureDir = ckconfig.ExpandHome(cfg.Calendar.FixtureDir)
	cfg.Calendar.OAuthClientPath = ckconfig.ExpandHome(cfg.Calendar.OAuthClientPath)
	cfg.Calendar.TokenPath = ckconfig.ExpandHome(cfg.Calendar.TokenPath)
	if cfg.DBPath == "" {
		paths, err := App().DefaultPaths()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.DBPath = paths.DBPath
	}
	if cfg.ReadsDBPath == "" {
		cfg.ReadsDBPath = filepath.Join(filepath.Dir(cfg.DBPath), "reads.db")
	}
	if cfg.WhispcrawlDB == "" {
		whispDefaults, _, err := wconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.WhispcrawlDB = whispDefaults.DBPath
	}
	if cfg.GmeetcrawlDB == "" {
		gmeetDefaults, _, err := gconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.GmeetcrawlDB = gmeetDefaults.DBPath
	}
	if cfg.ExportcrawlDB == "" {
		exportDefaults, _, err := econfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.ExportcrawlDB = exportDefaults.DBPath
	}
	if cfg.GraincrawlDB == "" {
		grainDefaults, _, err := grainconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.GraincrawlDB = grainDefaults.DBPath
	}
	if cfg.GranolacrawlDB == "" {
		granolaDefaults, _, err := granolaconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.GranolacrawlDB = granolaDefaults.DBPath
	}
	if cfg.FireflyescrawlDB == "" {
		firefliesDefaults, _, err := firefliesconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.FireflyescrawlDB = firefliesDefaults.DBPath
	}
	if cfg.FathomcrawlDB == "" {
		fathomDefaults, _, err := fathomconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.FathomcrawlDB = fathomDefaults.DBPath
	}
	if cfg.KrispcrawlDB == "" {
		krispDefaults, _, err := krispconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.KrispcrawlDB = krispDefaults.DBPath
	}
	if cfg.CirclebackcrawlDB == "" {
		circlebackDefaults, _, err := circlebackconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.CirclebackcrawlDB = circlebackDefaults.DBPath
	}
	if cfg.TldvcrawlDB == "" {
		tldvDefaults, _, err := tldvconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.TldvcrawlDB = tldvDefaults.DBPath
	}
	if cfg.PocketcrawlDB == "" {
		pocketDefaults, _, err := pocketconfig.Defaults()
		if err != nil {
			return Config{}, resolved, err
		}
		cfg.PocketcrawlDB = pocketDefaults.DBPath
	}
	cfg = fillSourceSections(cfg)
	for _, rule := range cfg.Privacy.Rules {
		if rule.Source == "granola" && rule.Class == "restricted" {
			rule.Source = "granola-mcp"
			cfg.Privacy.Rules = append([]privacy.Rule{rule}, cfg.Privacy.Rules...)
		}
	}
	if cfg.Calendar.OAuthClientPath == "" {
		cfg.Calendar.OAuthClientPath = cfg.GMeet.OAuthClientPath
	}
	if cfg.Calendar.TokenPath == "" {
		cfg.Calendar.TokenPath = cfg.GMeet.TokenPath
	}
	if err := registry.ValidatePaths(registry.IndexArchives(ConfigView(cfg), nil), cfg.DBPath, cfg.ReadsDBPath); err != nil {
		return Config{}, resolved, err
	}
	return cfg, resolved, nil
}

func fillSourceSections(cfg Config) Config {
	whispDefaults, _, _ := wconfig.Defaults()
	gmeetDefaults, _, _ := gconfig.Defaults()
	exportDefaults, _, _ := econfig.Defaults()
	grainDefaults, _, _ := grainconfig.Defaults()
	granolaDefaults, _, _ := granolaconfig.Defaults()
	firefliesDefaults, _, _ := firefliesconfig.Defaults()
	fathomDefaults, _, _ := fathomconfig.Defaults()
	krispDefaults, _, _ := krispconfig.Defaults()
	circlebackDefaults, _, _ := circlebackconfig.Defaults()
	tldvDefaults, _, _ := tldvconfig.Defaults()
	pocketDefaults, _, _ := pocketconfig.Defaults()
	if cfg.OpenWhispr.SourceDB == "" {
		cfg.OpenWhispr.SourceDB = whispDefaults.SourceDB
	}
	if cfg.OpenWhispr.CacheDir == "" {
		cfg.OpenWhispr.CacheDir = whispDefaults.CacheDir
	}
	if cfg.OpenWhispr.LogDir == "" {
		cfg.OpenWhispr.LogDir = whispDefaults.LogDir
	}
	if cfg.GMeet.CacheDir == "" {
		cfg.GMeet.CacheDir = gmeetDefaults.CacheDir
	}
	if cfg.GMeet.LogDir == "" {
		cfg.GMeet.LogDir = gmeetDefaults.LogDir
	}
	if len(cfg.GMeet.MeetFolderRoots) == 0 {
		cfg.GMeet.MeetFolderRoots = append([]string(nil), gmeetDefaults.MeetFolderRoots...)
	}
	if cfg.GMeet.OAuthClientPath == "" {
		cfg.GMeet.OAuthClientPath = gmeetDefaults.OAuthClientPath
	}
	if cfg.GMeet.TokenPath == "" {
		cfg.GMeet.TokenPath = gmeetDefaults.TokenPath
	}
	if cfg.ExportFile.CacheDir == "" {
		cfg.ExportFile.CacheDir = exportDefaults.CacheDir
	}
	if cfg.ExportFile.LogDir == "" {
		cfg.ExportFile.LogDir = exportDefaults.LogDir
	}
	if cfg.ExportFile.PrivacyClass == "" {
		cfg.ExportFile.PrivacyClass = exportDefaults.PrivacyClass
	}
	if cfg.Grain.CacheDir == "" {
		cfg.Grain.CacheDir = grainDefaults.CacheDir
	}
	if cfg.Grain.LogDir == "" {
		cfg.Grain.LogDir = grainDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Grain.PATRef) == "" {
		cfg.Grain.PATRef = secret.AccountGrainPAT
	}
	if cfg.Granola.CacheDir == "" {
		cfg.Granola.CacheDir = granolaDefaults.CacheDir
	}
	if cfg.Granola.LogDir == "" {
		cfg.Granola.LogDir = granolaDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Granola.APIKeyRef) == "" {
		cfg.Granola.APIKeyRef = secret.AccountGranolaAPIKey
	}
	if cfg.Fireflies.CacheDir == "" {
		cfg.Fireflies.CacheDir = firefliesDefaults.CacheDir
	}
	if cfg.Fireflies.LogDir == "" {
		cfg.Fireflies.LogDir = firefliesDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Fireflies.APIKeyRef) == "" {
		cfg.Fireflies.APIKeyRef = secret.AccountFirefliesAPIKey
	}
	if cfg.Fathom.CacheDir == "" {
		cfg.Fathom.CacheDir = fathomDefaults.CacheDir
	}
	if cfg.Fathom.LogDir == "" {
		cfg.Fathom.LogDir = fathomDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Fathom.APIKeyRef) == "" {
		cfg.Fathom.APIKeyRef = secret.AccountFathomAPIKey
	}
	if cfg.Krisp.CacheDir == "" {
		cfg.Krisp.CacheDir = krispDefaults.CacheDir
	}
	if cfg.Krisp.LogDir == "" {
		cfg.Krisp.LogDir = krispDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Krisp.APIKeyRef) == "" {
		cfg.Krisp.APIKeyRef = secret.AccountKrispAPIKey
	}
	if cfg.Circleback.CacheDir == "" {
		cfg.Circleback.CacheDir = circlebackDefaults.CacheDir
	}
	if cfg.Circleback.LogDir == "" {
		cfg.Circleback.LogDir = circlebackDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Circleback.APIKeyRef) == "" {
		cfg.Circleback.APIKeyRef = secret.AccountCirclebackAPIKey
	}
	if cfg.Tldv.CacheDir == "" {
		cfg.Tldv.CacheDir = tldvDefaults.CacheDir
	}
	if cfg.Tldv.LogDir == "" {
		cfg.Tldv.LogDir = tldvDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Tldv.APIKeyRef) == "" {
		cfg.Tldv.APIKeyRef = secret.AccountTldvAPIKey
	}
	if cfg.Pocket.CacheDir == "" {
		cfg.Pocket.CacheDir = pocketDefaults.CacheDir
	}
	if cfg.Pocket.LogDir == "" {
		cfg.Pocket.LogDir = pocketDefaults.LogDir
	}
	if strings.TrimSpace(cfg.Pocket.APIKeyRef) == "" {
		cfg.Pocket.APIKeyRef = secret.AccountPocketAPIKey
	}
	if strings.TrimSpace(cfg.Secrets.Provider) == "" {
		cfg.Secrets.Provider = secret.ProviderKeychain
	}
	return cfg
}

// WhispConfig projects the unified config into whispcrawl archive settings.
func (c Config) WhispConfig() wconfig.Config {
	return wconfig.Config{
		Version:  c.Version,
		DBPath:   c.WhispcrawlDB,
		CacheDir: c.OpenWhispr.CacheDir,
		LogDir:   c.OpenWhispr.LogDir,
		SourceDB: c.OpenWhispr.SourceDB,
	}
}

// GMeetConfig projects the unified config into gmeetcrawl archive settings.
func (c Config) GMeetConfig() gconfig.Config {
	return gconfig.Config{
		Version:               c.Version,
		DBPath:                c.GmeetcrawlDB,
		CacheDir:              c.GMeet.CacheDir,
		LogDir:                c.GMeet.LogDir,
		IncludePDFAttachments: c.GMeet.IncludePDFAttachments,
		MeetFolderRoots:       append([]string(nil), c.GMeet.MeetFolderRoots...),
		OAuthClientPath:       c.GMeet.OAuthClientPath,
		TokenPath:             c.GMeet.TokenPath,
	}
}

// ExportFileConfig projects the unified config into exportcrawl archive settings.
func (c Config) ExportFileConfig() econfig.Config {
	return econfig.Config{
		Version:      c.Version,
		DBPath:       c.ExportcrawlDB,
		CacheDir:     c.ExportFile.CacheDir,
		LogDir:       c.ExportFile.LogDir,
		SourceDir:    c.ExportFile.SourceDir,
		PrivacyClass: c.ExportFile.PrivacyClass,
	}
}

func (c Config) GrainConfig() grainconfig.Config {
	return grainconfig.Config{
		Version:         c.Version,
		DBPath:          c.GraincrawlDB,
		CacheDir:        c.Grain.CacheDir,
		LogDir:          c.Grain.LogDir,
		PATRef:          c.Grain.PATRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) GranolaConfig() granolaconfig.Config {
	return granolaconfig.Config{
		Version:         c.Version,
		DBPath:          c.GranolacrawlDB,
		CacheDir:        c.Granola.CacheDir,
		LogDir:          c.Granola.LogDir,
		APIKeyRef:       c.Granola.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) FirefliesConfig() firefliesconfig.Config {
	return firefliesconfig.Config{
		Version:         c.Version,
		DBPath:          c.FireflyescrawlDB,
		CacheDir:        c.Fireflies.CacheDir,
		LogDir:          c.Fireflies.LogDir,
		APIKeyRef:       c.Fireflies.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) FathomConfig() fathomconfig.Config {
	return fathomconfig.Config{
		Version:         c.Version,
		DBPath:          c.FathomcrawlDB,
		CacheDir:        c.Fathom.CacheDir,
		LogDir:          c.Fathom.LogDir,
		APIKeyRef:       c.Fathom.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) KrispConfig() krispconfig.Config {
	return krispconfig.Config{
		Version:         c.Version,
		DBPath:          c.KrispcrawlDB,
		CacheDir:        c.Krisp.CacheDir,
		LogDir:          c.Krisp.LogDir,
		APIKeyRef:       c.Krisp.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) CirclebackConfig() circlebackconfig.Config {
	return circlebackconfig.Config{
		Version:         c.Version,
		DBPath:          c.CirclebackcrawlDB,
		CacheDir:        c.Circleback.CacheDir,
		LogDir:          c.Circleback.LogDir,
		APIKeyRef:       c.Circleback.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) TldvConfig() tldvconfig.Config {
	return tldvconfig.Config{
		Version:         c.Version,
		DBPath:          c.TldvcrawlDB,
		CacheDir:        c.Tldv.CacheDir,
		LogDir:          c.Tldv.LogDir,
		APIKeyRef:       c.Tldv.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) PocketConfig() pocketconfig.Config {
	return pocketconfig.Config{
		Version:         c.Version,
		DBPath:          c.PocketcrawlDB,
		CacheDir:        c.Pocket.CacheDir,
		LogDir:          c.Pocket.LogDir,
		APIKeyRef:       c.Pocket.APIKeyRef,
		SecretsProvider: c.Secrets.Provider,
	}
}

func (c Config) SecretProvider() (secret.Provider, error) {
	return secret.NewProvider(secret.Options{
		Provider:  c.Secrets.Provider,
		OpCommand: c.Secrets.OpCommand,
	})
}

func Save(path string, cfg Config) error {
	dir := filepath.Dir(ckconfig.ExpandHome(path))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	_, defaultPath, err := Defaults()
	if err != nil {
		return err
	}
	if dir == filepath.Dir(defaultPath) {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("restrict config dir: %w", err)
		}
	}
	return ckconfig.WriteTOML(path, cfg, 0o600)
}

func EnsureDirs(cfg Config) error {
	for _, dir := range []string{filepath.Dir(cfg.DBPath), filepath.Dir(cfg.ReadsDBPath)} {
		if dir == "" || dir == "." {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	return nil
}

// ConfigView adapts Config for the adapter registry without an import cycle.
type ConfigView Config

func (c ConfigView) OpenWhisprArchiveDB() string { return c.WhispcrawlDB }
func (c ConfigView) GMeetArchiveDB() string      { return c.GmeetcrawlDB }
func (c ConfigView) ExportFileArchiveDB() string { return c.ExportcrawlDB }
func (c ConfigView) GrainArchiveDB() string      { return c.GraincrawlDB }
func (c ConfigView) GranolaMCPArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "granola-mcpcrawl.db")
}
func (c ConfigView) GranolaArchiveDB() string    { return c.GranolacrawlDB }
func (c ConfigView) FirefliesArchiveDB() string  { return c.FireflyescrawlDB }
func (c ConfigView) FathomArchiveDB() string     { return c.FathomcrawlDB }
func (c ConfigView) KrispArchiveDB() string      { return c.KrispcrawlDB }
func (c ConfigView) CirclebackArchiveDB() string { return c.CirclebackcrawlDB }
func (c ConfigView) TldvArchiveDB() string       { return c.TldvcrawlDB }
func (c ConfigView) PocketArchiveDB() string     { return c.PocketcrawlDB }
func (c ConfigView) WhispConfig() wconfig.Config { return Config(c).WhispConfig() }
func (c ConfigView) GMeetConfig() gconfig.Config { return Config(c).GMeetConfig() }
func (c ConfigView) ExportFileConfig() econfig.Config {
	return Config(c).ExportFileConfig()
}
func (c ConfigView) GrainConfig() grainconfig.Config {
	return Config(c).GrainConfig()
}
func (c ConfigView) GranolaConfig() granolaconfig.Config {
	return Config(c).GranolaConfig()
}
func (c ConfigView) FirefliesConfig() firefliesconfig.Config {
	return Config(c).FirefliesConfig()
}
func (c ConfigView) FathomConfig() fathomconfig.Config {
	return Config(c).FathomConfig()
}
func (c ConfigView) KrispConfig() krispconfig.Config {
	return Config(c).KrispConfig()
}
func (c ConfigView) CirclebackConfig() circlebackconfig.Config {
	return Config(c).CirclebackConfig()
}
func (c ConfigView) TldvConfig() tldvconfig.Config {
	return Config(c).TldvConfig()
}
func (c ConfigView) PocketConfig() pocketconfig.Config {
	return Config(c).PocketConfig()
}

func (c ConfigView) ZoomArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "zoomcrawl.db")
}
func (c ConfigView) TeamsArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "teamscrawl.db")
}
func (c ConfigView) OtterArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "ottercrawl.db")
}
func (c ConfigView) ZoomConfig() (string, string, string) {
	return c.Zoom.TokenRef, c.Zoom.From, c.Zoom.To
}
func (c ConfigView) TeamsConfig() (string, []string) { return c.Teams.TokenRef, c.Teams.MeetingIDs }
func (c ConfigView) OtterTokenRef() string           { return c.Otter.TokenRef }

func (c ConfigView) OpenClawArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "openclawcrawl.db")
}

func (c ConfigView) ForesightArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "foresightcrawl.db")
}

func (c ConfigView) ChatGPTMeetingsArchiveDB() string {
	return filepath.Join(filepath.Dir(c.DBPath), "chatgpt-meetingscrawl.db")
}
