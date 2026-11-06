package kubeconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/auth"
	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/fileutil"
	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/websession"
)

type tokenContext struct {
	name      string
	tokenFile string
	config    *rest.Config
}

const tokenWorkers = 8

// RefreshTokens authenticates with RH SSO, skips valid context tokens, and
// obtains missing/expired tokens from each cluster's UI in parallel. It waits for
// all context jobs and reports their errors together. Kubeconfigs are only read.
func RefreshTokens(ctx context.Context, dir string, options auth.SSOOptions, logger *zap.Logger) error {
	// Validate local inputs before initiating interactive authentication.
	contexts, err := loadTokenContexts(dir)
	if err != nil {
		return err
	}
	var session *websession.Session
	if len(contexts) > 0 {
		logger.Info("checking RH SSO authentication")
		session, err = auth.EnsureSSO(ctx, options)
		if err != nil {
			return err
		}
	}
	jobs := make(chan int)
	errs := make([]error, len(contexts))
	var workers sync.WaitGroup
	for range min(tokenWorkers, len(contexts)) {
		workers.Go(func() {
			for i := range jobs {
				if err := contexts[i].refreshToken(ctx, session, logger); err != nil {
					errs[i] = fmt.Errorf("context %q: %w", contexts[i].name, err)
				}
			}
		})
	}
	for i := range contexts {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	logger.Info("kubeconfig token refresh completed", zap.String("directory", dir), zap.Int("contexts", len(contexts)))
	return nil
}

func (entry tokenContext) refreshToken(ctx context.Context, session *websession.Session, logger *zap.Logger) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	log := logger.With(zap.String("context", entry.name))
	valid, err := entry.validToken(ctx)
	if err != nil {
		return err
	}
	if valid {
		log.Info("existing token is valid; skipping")
		return nil
	}
	endpoint, err := auth.OAuthEndpoint(entry.config.Host)
	if err != nil {
		return err
	}
	log.Info("requesting user token")
	token, err := auth.UserToken(ctx, session, endpoint)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fileutil.WritePrivate(entry.tokenFile, []byte(token+"\n")); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	log.Info("user token saved", zap.String("path", entry.tokenFile))
	return nil
}

func loadTokenContexts(dir string) ([]tokenContext, error) {
	configs, err := loadConfigs(dir)
	if err != nil {
		return nil, err
	}
	unique := make(map[string]tokenContext)
	for _, config := range configs {
		for _, name := range slices.Sorted(maps.Keys(config.Contexts)) {
			if _, found := unique[name]; found {
				continue
			}
			entry := config.Contexts[name]
			if entry == nil || config.Clusters[entry.Cluster] == nil {
				return nil, fmt.Errorf("context %q: missing cluster", name)
			}
			user := config.AuthInfos[entry.AuthInfo]
			if user == nil || user.TokenFile == "" {
				return nil, fmt.Errorf("context %q: user must define tokenFile", name)
			}
			// Build the cluster transport without loading a possibly absent token
			// file or running exec/auth-provider plugins. Only the token is tested.
			copy := config.DeepCopy()
			copy.AuthInfos[entry.AuthInfo] = &clientcmdapi.AuthInfo{}
			restConfig, err := clientcmd.NewNonInteractiveClientConfig(*copy, name, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
			if err != nil {
				return nil, fmt.Errorf("context %q: %w", name, err)
			}
			restConfig.Timeout = 30 * time.Second
			unique[name] = tokenContext{name: name, tokenFile: user.TokenFile, config: restConfig}
		}
	}
	result := make([]tokenContext, 0, len(unique))
	for _, name := range slices.Sorted(maps.Keys(unique)) {
		result = append(result, unique[name])
	}
	return result, nil
}

func (entry tokenContext) validToken(ctx context.Context) (bool, error) {
	data, err := os.ReadFile(entry.tokenFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return false, nil
	}
	client, err := rest.HTTPClientFor(entry.config)
	if err != nil {
		return false, fmt.Errorf("create cluster client: %w", err)
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	target, err := url.JoinPath(entry.config.Host, "/apis/user.openshift.io/v1/users/~")
	if err != nil {
		return false, fmt.Errorf("build user API URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("check existing token: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return false, nil
	}
	if response.StatusCode != http.StatusOK {
		return false, fmt.Errorf("check existing token: unexpected HTTP status %d", response.StatusCode)
	}
	var user struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
	}
	if err := json.NewDecoder(response.Body).Decode(&user); err != nil {
		return false, fmt.Errorf("read current user: %w", err)
	}
	return user.Metadata.Name != "" && user.Metadata.Name != "system:anonymous", nil
}
