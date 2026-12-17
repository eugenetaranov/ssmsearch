package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"ssmsearch/internal/cache"
	"ssmsearch/internal/output"
	"ssmsearch/internal/search"
	"ssmsearch/internal/spinner"
	"ssmsearch/internal/ssm"
	"ssmsearch/internal/tui"
	"ssmsearch/internal/update"
)

var (
	version   = "dev"
	gitCommit = "unknown"
)

func main() {
	// Simple CLI flags
	listAll := flag.Bool("l", false, "list all SSM parameters")
	interactive := flag.Bool("i", false, "interactive search UI: -i [terms]")
	searchMode := flag.Bool("s", false, "search mode - terms as positional args")
	refresh := flag.Bool("r", false, "refresh cache (use with -s)")
	tree := flag.Bool("t", false, "display output as tree")
	getParam := flag.Bool("g", false, "get single parameter value: -g /path")
	copyParam := flag.Bool("cp", false, "copy parameter: -cp src dest1 [dest2 ...]")
	writeParam := flag.Bool("w", false, "write parameter: -w /path [value]")
	yes := flag.Bool("y", false, "skip confirmation prompt (use with -w or -cp)")
	dumpAll := flag.Bool("a", false, "dump all parameters with values")
	outFormat := flag.String("o", "text", "output format: text, json or yaml")
	searchIn := flag.String("in", "keys", "search in: keys, values or both")
	showVersion := flag.Bool("v", false, "show version and exit")
	selfUpdate := flag.Bool("update", false, "check for a newer release and update")

	// AWS options
	region := flag.String("region", "", "AWS region")
	profile := flag.String("profile", "", "AWS profile")
	path := flag.String("p", "/", "parameter path prefix for listing")
	decrypt := flag.Bool("d", true, "decrypt SecureString values")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "ssmsearch - AWS SSM Parameter Store CLI\n\n")
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch term1 term2     Search parameters matching all terms (same as -s)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -in values term Search in values (-in keys|values|both)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -i [terms]      Interactive search UI (tab switches keys/values/both)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -a              Dump all parameters with values\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -a -o json      Dump as JSON (-o text|json|yaml, also for search and -l)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -l              List all parameters\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -l -p /app/     List parameters under /app/\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -s term1 term2  Search parameters matching all terms\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -s -r term      Refresh cache and search\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -r              Refresh cache only\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -t              Tree view of all parameters\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -t -p /app/     Tree view under /app/\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -t -s term      Tree view of search results\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -g /path        Get single parameter value (just the value)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -cp src dest    Copy parameter value from src to dest\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -w /path value  Write/update parameter value\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch -w /path        Prompt for value interactively\n")
		fmt.Fprintf(os.Stderr, "  echo val | ssmsearch -w /path  Write value from stdin\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch version         Show version and check for a newer release (also -v)\n")
		fmt.Fprintf(os.Stderr, "  ssmsearch version up      Update to the latest release (also -update)\n")
		fmt.Fprintf(os.Stderr, "\nFlags:\n")
		flag.PrintDefaults()
	}

	os.Args = reorderArgs(os.Args)
	flag.Parse()

	// Version
	if *showVersion {
		printVersion(false)
		os.Exit(0)
	}

	// Collect search terms from positional args
	searchTerms := flag.Args()

	// "version" and "version up" are commands, not search terms, and never
	// touch AWS. Use -s to search for the literal term.
	if flag.NFlag() == 0 && len(searchTerms) > 0 && searchTerms[0] == "version" {
		switch {
		case len(searchTerms) == 1:
			printVersion(true)
			os.Exit(0)
		case len(searchTerms) == 2 && (searchTerms[1] == "up" || searchTerms[1] == "update"):
			*selfUpdate = true
			searchTerms = nil
		}
	}

	format, ok := output.ParseFormat(*outFormat)
	if !ok {
		fmt.Fprintf(os.Stderr, "Error: -o must be text, json or yaml\n")
		os.Exit(1)
	}
	scope, ok := search.ParseScope(*searchIn)
	if !ok {
		fmt.Fprintf(os.Stderr, "Error: -in must be keys, values or both\n")
		os.Exit(1)
	}
	if format != output.Text && (*tree || *interactive || *getParam || *copyParam || *writeParam) {
		fmt.Fprintf(os.Stderr, "Error: -o cannot be used with -t, -i, -g, -cp or -w\n")
		os.Exit(1)
	}

	// Validate dump mode takes no terms and no other commands
	if *dumpAll {
		if len(searchTerms) > 0 {
			fmt.Fprintf(os.Stderr, "Error: -a takes no search terms (use -p to limit the path)\n")
			os.Exit(1)
		}
		if *listAll || *searchMode || *tree || *interactive || *getParam || *copyParam || *writeParam {
			fmt.Fprintf(os.Stderr, "Error: -a cannot be used with other commands\n")
			os.Exit(1)
		}
	}

	// Validate search mode requires terms
	if *searchMode && len(searchTerms) == 0 {
		fmt.Fprintf(os.Stderr, "Error: -s requires at least one search term\n")
		os.Exit(1)
	}

	// Validate get mode requires exactly 1 arg and no other flags
	if *getParam {
		if len(searchTerms) != 1 {
			fmt.Fprintf(os.Stderr, "Error: -g requires exactly one parameter path\n")
			os.Exit(1)
		}
		if !strings.HasPrefix(searchTerms[0], "/") {
			fmt.Fprintf(os.Stderr, "Error: parameter path must start with /\n")
			os.Exit(1)
		}
		if *listAll || *searchMode || *refresh || *tree || *copyParam || *writeParam {
			fmt.Fprintf(os.Stderr, "Error: -g cannot be used with other flags\n")
			os.Exit(1)
		}
	}

	// Validate copy mode requires at least 2 args and no other flags
	if *copyParam {
		if len(searchTerms) < 2 {
			fmt.Fprintf(os.Stderr, "Error: -cp requires source and at least one destination\n")
			os.Exit(1)
		}
		if *listAll || *searchMode || *refresh || *tree || *writeParam {
			fmt.Fprintf(os.Stderr, "Error: -cp cannot be used with other flags\n")
			os.Exit(1)
		}
	}

	// Validate write mode requires one or two args and no other flags
	if *writeParam {
		if len(searchTerms) < 1 || len(searchTerms) > 2 {
			fmt.Fprintf(os.Stderr, "Error: -w requires parameter path and optional value\n")
			os.Exit(1)
		}
		if !strings.HasPrefix(searchTerms[0], "/") {
			fmt.Fprintf(os.Stderr, "Error: parameter path must start with /\n")
			os.Exit(1)
		}
		if *listAll || *searchMode || *refresh || *tree || *copyParam {
			fmt.Fprintf(os.Stderr, "Error: -w cannot be used with other flags\n")
			os.Exit(1)
		}
	}

	noCommand := !*listAll && !*searchMode && !*tree && !*copyParam && !*writeParam && !*getParam && !*dumpAll
	switch {
	case *selfUpdate:
		// Handled below, needs no command
	case *interactive:
		if !noCommand {
			fmt.Fprintf(os.Stderr, "Error: -i cannot be used with other commands\n")
			os.Exit(1)
		}
	case noCommand && len(searchTerms) > 0:
		// Bare terms search, same as -s (with -r: refresh, then search)
		*searchMode = true
	case noCommand && !*refresh:
		flag.Usage()
		os.Exit(0)
	}

	// Setup context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	if *selfUpdate {
		if err := runUpdate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Create SSM client
	client, err := ssm.NewClient(ctx, ssm.ClientOptions{
		Region:  *region,
		Profile: *profile,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	var params []ssm.Parameter

	switch {
	case *interactive:
		err = runInteractive(ctx, client, strings.Join(searchTerms, " "), *path, scope, *refresh, *decrypt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	case *getParam:
		sp := spinner.Start("Fetching " + searchTerms[0])
		params, err := client.GetParameters(ctx, []string{searchTerms[0]}, *decrypt)
		sp.Stop()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if len(params) == 0 {
			fmt.Fprintf(os.Stderr, "Error: parameter not found: %s\n", searchTerms[0])
			os.Exit(1)
		}
		fmt.Print(params[0].Value)
		os.Exit(0)
	case *writeParam:
		var valueArg string
		if len(searchTerms) == 2 {
			valueArg = searchTerms[1]
		}
		err = writeParameter(ctx, client, searchTerms[0], valueArg, *yes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	case *copyParam:
		err = copyParameter(ctx, client, searchTerms[0], searchTerms[1:], *yes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	case *dumpAll:
		params, err = listParams(ctx, client, *path, *decrypt)
	case *tree && !*searchMode:
		params, err = listParams(ctx, client, *path, false)
	case *listAll && !*searchMode:
		params, err = listParams(ctx, client, *path, false)
	case *searchMode && scope != search.Keys:
		params, err = searchValues(ctx, client, searchTerms, *path, scope, *refresh, *decrypt)
	case *searchMode && (*listAll || *tree):
		params, err = searchKeysOnly(ctx, client, searchTerms, *path, *refresh)
	case *searchMode:
		params, err = searchWithCache(ctx, client, searchTerms, *path, *refresh, *decrypt)
	case *refresh:
		err = refreshCache(ctx, client)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if noCommand && !*searchMode {
		return // refresh only, nothing to print
	}

	// Output params
	if *tree {
		printTree(params, *path)
	} else if err := output.Write(os.Stdout, params, format, *listAll); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// printVersion prints the running version and, when checkLatest is set,
// whether a newer release is available.
func printVersion(checkLatest bool) {
	fmt.Printf("ssmsearch %s (commit: %s)\n", version, gitCommit)
	if !checkLatest {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sp := spinner.Start("Checking latest release...")
	latest, err := update.Latest(ctx)
	sp.Stop()
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "Could not check latest release: %v\n", err)
	case update.IsNewer(version, latest):
		fmt.Printf("Update available: %s (run: ssmsearch version up)\n", latest)
	default:
		fmt.Println("Up to date")
	}
}

// runUpdate replaces the running binary with the latest release, if newer.
func runUpdate(ctx context.Context) error {
	sp := spinner.Start("Checking latest release...")
	defer sp.Stop()

	latest, err := update.Latest(ctx)
	if err != nil {
		return err
	}
	if !update.IsNewer(version, latest) {
		sp.Stop()
		fmt.Printf("ssmsearch %s is up to date (latest: %s)\n", version, latest)
		return nil
	}

	path, err := update.Apply(ctx, latest, sp.Update)
	if err != nil {
		return fmt.Errorf("update %s -> %s: %w", version, latest, err)
	}
	sp.Stop()
	fmt.Printf("Updated %s: %s -> %s\n", path, version, latest)
	return nil
}

type treeNode struct {
	children map[string]*treeNode
}

func buildTree(params []ssm.Parameter, prefix string) *treeNode {
	root := &treeNode{children: make(map[string]*treeNode)}

	for _, p := range params {
		// Strip prefix for cleaner display
		path := strings.TrimPrefix(p.Name, prefix)
		path = strings.TrimPrefix(path, "/")
		parts := strings.Split(path, "/")

		node := root
		for _, part := range parts {
			if node.children[part] == nil {
				node.children[part] = &treeNode{
					children: make(map[string]*treeNode),
				}
			}
			node = node.children[part]
		}
	}
	return root
}

func printTree(params []ssm.Parameter, prefix string) {
	if len(params) == 0 {
		return
	}

	root := buildTree(params, prefix)

	// Print prefix as root
	if prefix != "/" {
		fmt.Println(prefix)
	} else {
		fmt.Println("/")
	}

	printNode(root, "")
}

func printNode(node *treeNode, indent string) {
	// Get sorted children names
	names := make([]string, 0, len(node.children))
	for name := range node.children {
		names = append(names, name)
	}
	sort.Strings(names)

	for i, name := range names {
		child := node.children[name]
		isLast := i == len(names)-1

		// Print branch
		if isLast {
			fmt.Print(indent + "└── ")
		} else {
			fmt.Print(indent + "├── ")
		}

		// Print name
		fmt.Println(name)

		// Recurse with updated indent
		newIndent := indent
		if isLast {
			newIndent += "    "
		} else {
			newIndent += "│   "
		}
		printNode(child, newIndent)
	}
}

func copyParameter(ctx context.Context, client ssm.Client, src string, dests []string, skipConfirm bool) error {
	// Get source parameter
	sp := spinner.Start("Fetching " + src)
	params, err := client.GetParameters(ctx, []string{src}, true)
	sp.Stop()
	if err != nil {
		return err
	}
	if len(params) == 0 {
		return fmt.Errorf("source parameter not found: %s", src)
	}

	srcParam := params[0]
	var reader *bufio.Reader
	if !skipConfirm {
		reader = bufio.NewReader(os.Stdin)
	}

	for _, dest := range dests {
		if !skipConfirm {
			fmt.Printf("Copy %s -> %s? [y/N] ", src, dest)
			answer, err := reader.ReadString('\n')
			if err != nil {
				return err
			}
			answer = strings.TrimSpace(strings.ToLower(answer))
			if answer != "y" && answer != "yes" {
				fmt.Printf("Skipped %s\n", dest)
				continue
			}
		}

		sp := spinner.Start("Writing " + dest)
		err = client.PutParameter(ctx, dest, srcParam.Value, srcParam.Type, true)
		sp.Stop()
		if err != nil {
			return err
		}
		fmt.Printf("Copied %s -> %s\n", src, dest)
	}

	return nil
}

func writeParameter(ctx context.Context, client ssm.Client, path, valueArg string, skipConfirm bool) error {
	// Check if parameter exists to preserve type
	paramType := "String"
	sp := spinner.Start("Checking " + path)
	existing, err := client.GetParameters(ctx, []string{path}, false)
	sp.Stop()
	if err == nil && len(existing) > 0 {
		paramType = existing[0].Type
	}

	var valueStr string

	if valueArg != "" {
		// Use value from argument
		valueStr = valueArg
	} else {
		// Check if stdin is piped
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			// Read value from stdin pipe
			value, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fmt.Errorf("reading input: %w", err)
			}
			valueStr = string(value)
		} else {
			// Interactive: prompt for value
			tty, err := os.Open("/dev/tty")
			if err != nil {
				return fmt.Errorf("cannot open terminal: %w", err)
			}
			defer func() { _ = tty.Close() }()

			fmt.Printf("Enter value for %s (%s) — press Ctrl+D when done:\n", path, paramType)
			value, err := io.ReadAll(tty)
			if err != nil {
				return fmt.Errorf("reading input: %w", err)
			}
			valueStr = string(value)
		}
	}

	valueStr = strings.TrimSpace(valueStr)
	if valueStr == "" {
		return fmt.Errorf("empty value provided")
	}

	if !skipConfirm {
		tty, err := os.Open("/dev/tty")
		if err != nil {
			return fmt.Errorf("cannot open terminal for confirmation: %w", err)
		}
		defer func() { _ = tty.Close() }()

		fmt.Printf("Write to %s (%s)? [y/N] ", path, paramType)
		reader := bufio.NewReader(tty)
		answer, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		answer = strings.TrimSpace(strings.ToLower(answer))
		if answer != "y" && answer != "yes" {
			fmt.Println("Cancelled")
			return nil
		}
	}

	sp = spinner.Start("Writing " + path)
	err = client.PutParameter(ctx, path, valueStr, paramType, true)
	sp.Stop()
	if err != nil {
		return err
	}

	fmt.Printf("Wrote %s\n", path)
	return nil
}

func refreshCache(ctx context.Context, client ssm.Client) error {
	sp := spinner.Start("Resolving AWS account...")
	defer sp.Stop()

	accountID, err := client.GetAccountID(ctx)
	if err != nil {
		return err
	}

	c, err := cache.New()
	if err != nil {
		return err
	}

	// Remove existing cache
	region := client.Region()
	if err := c.Remove(accountID, region); err != nil {
		return err
	}

	entries, err := fetchAllEntries(ctx, client, sp.Update)
	if err != nil {
		return err
	}

	// Save to cache
	if err := c.Save(accountID, region, entries); err != nil {
		return err
	}

	sp.Stop()
	fmt.Fprintf(os.Stderr, "Cache refreshed: %d parameters\n", len(entries))
	return nil
}

func searchWithCache(ctx context.Context, client ssm.Client, terms []string, pathPrefix string, refresh, decrypt bool) ([]ssm.Parameter, error) {
	sp := spinner.Start("Resolving AWS account...")
	defer sp.Stop()

	entries, err := loadEntries(ctx, client, refresh, sp.Update)
	if err != nil {
		return nil, err
	}

	matchedKeys := search.Filter(search.ByPrefix(cache.Names(entries), pathPrefix), terms)
	if len(matchedKeys) == 0 {
		return nil, nil
	}

	// Fetch values for matched keys
	sp.Update(fmt.Sprintf("Fetching %d values...", len(matchedKeys)))
	return client.GetParameters(ctx, matchedKeys, decrypt)
}

// searchValues searches parameter values (or names and values). String values
// come from the cache; SecureString values are fetched for this run only.
func searchValues(ctx context.Context, client ssm.Client, terms []string, pathPrefix string, scope search.Scope, refresh, decrypt bool) ([]ssm.Parameter, error) {
	sp := spinner.Start("Resolving AWS account...")
	defer sp.Stop()

	entries, err := loadEntries(ctx, client, refresh, sp.Update)
	if err != nil {
		return nil, err
	}

	items := toItems(entries, pathPrefix)
	if decrypt {
		secrets, err := loadSecureValues(ctx, client, secretNames(items), sp.Update)
		if err != nil {
			return nil, err
		}
		for i := range items {
			if v, ok := secrets[items[i].Name]; ok {
				items[i].Value = v
			}
		}
	}

	matched := search.FilterItems(items, terms, scope)
	params := make([]ssm.Parameter, len(matched))
	for i, it := range matched {
		params[i] = ssm.Parameter{Name: it.Name, Value: it.Value}
	}
	return params, nil
}

// toItems converts the cached entries under pathPrefix to search items.
func toItems(entries []cache.Entry, pathPrefix string) []search.Item {
	var items []search.Item
	for _, e := range entries {
		if pathPrefix != "" && pathPrefix != "/" && !strings.HasPrefix(e.Name, pathPrefix) {
			continue
		}
		items = append(items, search.Item{Name: e.Name, Value: e.Value, Secret: e.Type == cache.SecureString})
	}
	return items
}

func secretNames(items []search.Item) []string {
	var names []string
	for _, it := range items {
		if it.Secret {
			names = append(names, it.Name)
		}
	}
	return names
}

// loadSecureValues fetches the decrypted values of the named SecureString
// parameters. They are kept in memory only, never cached on disk.
func loadSecureValues(ctx context.Context, client ssm.Client, names []string, progress func(string)) (map[string]string, error) {
	values := make(map[string]string, len(names))
	// Chunked so progress can be reported; GetParameters batches further.
	const chunk = 50
	for i := 0; i < len(names); i += chunk {
		progress(fmt.Sprintf("Fetching secrets... %d/%d", i, len(names)))
		params, err := client.GetParameters(ctx, names[i:min(i+chunk, len(names))], true)
		if err != nil {
			return nil, err
		}
		for _, p := range params {
			values[p.Name] = p.Value
		}
	}
	return values, nil
}

// loadEntries returns all parameters for the current account and region, from
// the local cache when present (and refresh is false), otherwise from AWS.
// SecureString entries carry no value.
func loadEntries(ctx context.Context, client ssm.Client, refresh bool, progress func(string)) ([]cache.Entry, error) {
	progress("Resolving AWS account...")
	accountID, err := client.GetAccountID(ctx)
	if err != nil {
		return nil, err
	}
	region := client.Region()

	c, err := cache.New()
	if err != nil {
		return nil, err
	}

	if refresh {
		if err := c.Remove(accountID, region); err != nil {
			return nil, err
		}
	} else if entries, err := c.Load(accountID, region); err == nil {
		return entries, nil
	}

	entries, err := fetchAllEntries(ctx, client, progress)
	if err != nil {
		return nil, err
	}
	if err := c.Save(accountID, region, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// runInteractive launches the TUI and prints the chosen parameter's value.
func runInteractive(ctx context.Context, client ssm.Client, query, pathPrefix string, scope search.Scope, refresh, decrypt bool) error {
	p, err := tui.Run(ctx, tui.Options{
		Client:  client,
		Prefix:  pathPrefix,
		Query:   query,
		Scope:   scope,
		Decrypt: decrypt,
		Load: func(ctx context.Context, forceRefresh bool, progress func(string)) ([]search.Item, error) {
			entries, err := loadEntries(ctx, client, refresh || forceRefresh, progress)
			refresh = false // -r applies to the initial load only
			return toItems(entries, pathPrefix), err
		},
		LoadSecure: func(ctx context.Context, names []string, progress func(string)) (map[string]string, error) {
			return loadSecureValues(ctx, client, names, progress)
		},
	})
	if err != nil {
		return err
	}
	if p != nil {
		fmt.Print(p.Value)
		if isTerminal(os.Stdout) {
			fmt.Println()
		}
	}
	return nil
}

func isTerminal(f *os.File) bool {
	stat, err := f.Stat()
	if err != nil {
		return false
	}
	return stat.Mode()&os.ModeCharDevice != 0
}

// fetchAllEntries lists every parameter in the account, reporting progress.
// SecureString values are dropped; they are never decrypted here.
func fetchAllEntries(ctx context.Context, client ssm.Client, progress func(string)) ([]cache.Entry, error) {
	const msg = "Fetching parameters..."
	progress(msg)
	allParams, err := client.ListParameters(ctx, ssm.ListOptions{
		Path:      "/",
		Recursive: true,
		Decrypt:   false, // String values come back in plain text anyway
		Progress: func(n int) {
			progress(fmt.Sprintf("%s %d", msg, n))
		},
	})
	if err != nil {
		return nil, err
	}

	entries := make([]cache.Entry, len(allParams))
	for i, p := range allParams {
		entries[i] = cache.Entry{Name: p.Name, Type: p.Type}
		if p.Type != cache.SecureString {
			entries[i].Value = p.Value
		}
	}
	return entries, nil
}

// listParams lists parameters under path live from AWS. list/tree only show
// names and pass decrypt=false; the dump passes the -d setting.
func listParams(ctx context.Context, client ssm.Client, path string, decrypt bool) ([]ssm.Parameter, error) {
	const msg = "Listing parameters..."
	sp := spinner.Start(msg)
	defer sp.Stop()
	return client.ListParameters(ctx, ssm.ListOptions{
		Path:      path,
		Recursive: true,
		Decrypt:   decrypt,
		Progress: func(n int) {
			sp.Update(fmt.Sprintf("%s %d", msg, n))
		},
	})
}

func searchKeysOnly(ctx context.Context, client ssm.Client, terms []string, pathPrefix string, refresh bool) ([]ssm.Parameter, error) {
	sp := spinner.Start("Resolving AWS account...")
	defer sp.Stop()

	entries, err := loadEntries(ctx, client, refresh, sp.Update)
	if err != nil {
		return nil, err
	}

	// Return as Parameters with only Name set (no value fetch)
	matchedKeys := search.Filter(search.ByPrefix(cache.Names(entries), pathPrefix), terms)
	params := make([]ssm.Parameter, len(matchedKeys))
	for i, k := range matchedKeys {
		params[i] = ssm.Parameter{Name: k}
	}
	return params, nil
}

// reorderArgs moves flags before positional arguments to work around
// Go's flag package stopping at the first non-flag argument.
func reorderArgs(args []string) []string {
	var flags, positional []string
	flags = append(flags, args[0]) // program name

	i := 1
	for i < len(args) {
		if strings.HasPrefix(args[i], "-") {
			flags = append(flags, args[i])
			// Check if this flag takes a value: -p, -region, -profile, -o, -in
			if i+1 < len(args) && (args[i] == "-p" || args[i] == "-region" || args[i] == "-profile" || args[i] == "-o" || args[i] == "-in") {
				flags = append(flags, args[i+1])
				i++
			}
		} else {
			positional = append(positional, args[i])
		}
		i++
	}
	return append(flags, positional...)
}
