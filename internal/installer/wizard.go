package installer

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ConfigWizard handles interactive main.json configuration prompts.
type ConfigWizard struct {
	in  *bufio.Reader
	out io.Writer
}

func NewConfigWizard(in io.Reader, out io.Writer) *ConfigWizard {
	return &ConfigWizard{in: bufio.NewReader(in), out: out}
}

func (w *ConfigWizard) prompt(msg string) string {
	_, _ = fmt.Fprint(w.out, msg)
	line, _ := w.in.ReadString('\n')
	return strings.TrimSpace(line)
}

func (w *ConfigWizard) Confirm(message string, defaultVal bool) bool {
	suffix := "(y/N)"
	if defaultVal {
		suffix = "(Y/n)"
	}
	for {
		resp := strings.ToLower(w.prompt(fmt.Sprintf("%s %s: ", message, suffix)))
		switch resp {
		case "":
			return defaultVal
		case "y", "yes":
			return true
		case "n", "no":
			return false
		default:
			_, _ = fmt.Fprintln(w.out, "Invalid input, please type y or n")
		}
	}
}

func splitCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (w *ConfigWizard) chooseStatusDisplayType() string {
	for {
		choice := strings.ToLower(w.prompt("Status display type under profile name (name/state/details) [Default: details]: "))
		switch choice {
		case "":
			return "details"
		case "name", "state", "details":
			return choice
		default:
			_, _ = fmt.Fprintln(w.out, "Invalid input, please enter name, state, or details")
		}
	}
}

// Run executes the interactive setup wizard and writes main.json.
func (w *ConfigWizard) Run(configPath string, useExisting bool) error {
	_, _ = fmt.Fprintf(w.out, "\nWelcome to the Jellyfin-RPC installer\n[https://github.com/%s]\n\n", Repo)

	if _, err := os.Stat(configPath); err == nil {
		_, _ = fmt.Fprintf(w.out, "Found existing config: %s\n", configPath)
		if useExisting || w.Confirm("Use existing config?", false) {
			_, _ = fmt.Fprintln(w.out, "Using existing config")
			return nil
		}
	}

	jellyfin := w.promptJellyfin()
	discord := w.promptDiscord()
	imgur, catbox, images := w.promptImages()

	cfg := map[string]any{
		"jellyfin": jellyfin,
		"discord":  discord,
		"imgur":    imgur,
		"catbox":   catbox,
		"images":   images,
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(configPath, append(data, '\n'), 0o600); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w.out, "\nPlaced config at '%s'\n", configPath)
	return nil
}

func (w *ConfigWizard) promptJellyfin() map[string]any {
	_, _ = fmt.Fprintln(w.out, "----------Jellyfin----------")
	url := w.prompt("URL (include http/https): ")
	apiKey := w.prompt(fmt.Sprintf("API key [Create one here: %s/web/index.html#/dashboard/keys]: ", strings.TrimRight(url, "/")))
	_, _ = fmt.Fprintln(w.out, "Enter a single username or enter multiple usernames in a comma separated list.")
	usernames := splitCSV(w.prompt("username[s]: "))
	if len(usernames) == 0 {
		usernames = []string{""}
	}

	var selfSigned any
	if strings.HasPrefix(url, "https://") && w.Confirm("Are you using a self signed certificate?", false) {
		selfSigned = true
	}

	_, _ = fmt.Fprintln(w.out, "If you dont want anything else you can just press enter through all of these")
	statusDisplay := w.chooseStatusDisplayType()

	music := map[string]any{"status_display_type": statusDisplay}
	if w.Confirm("Do you want to customize music display?", false) {
		_, _ = fmt.Fprintln(w.out, "Enter what you would like to be shown in a comma separated list (year, album, genres)")
		if d := splitCSV(w.prompt("[Default: genres]: ")); len(d) > 0 {
			music["display"] = d
		}
		if sep := w.prompt("Separator [Default: -]: "); sep != "" {
			music["separator"] = sep
		}
	}

	movies := map[string]any{"status_display_type": statusDisplay}
	if w.Confirm("Do you want to customize movie display?", false) {
		_, _ = fmt.Fprintln(w.out, "Enter what you would like to be shown in a comma separated list (year, critic-score, community-score, genres)")
		if d := splitCSV(w.prompt("[Default: genres]: ")); len(d) > 0 {
			movies["display"] = d
		}
		if sep := w.prompt("Separator [Default: -]: "); sep != "" {
			movies["separator"] = sep
		}
	}

	var blacklist any
	if w.Confirm("Do you want to blacklist media types or libraries?", false) {
		_, _ = fmt.Fprintln(w.out, "Media types 1/2")
		mt := splitCSV(w.prompt("Valid types are music, movie, episode and/or livetv [Default: ]: "))
		_, _ = fmt.Fprintln(w.out, "Libraries 2/2")
		libs := splitCSV(w.prompt("Enter libraries to blacklist [Default: ]: "))
		blacklist = map[string]any{"media_types": mt, "libraries": libs}
	}

	showSimple := !w.Confirm("Do you want to see episode names in the activity?", true)
	var appendPrefix, addDivider any
	if w.Confirm("Do you want to add a leading 0 to season and episode numbers?", false) {
		appendPrefix = true
	}
	if w.Confirm("Do you want to add a divider between numbers, ex. S01 - E01?", false) {
		addDivider = true
	}

	return map[string]any{
		"url":              url,
		"api_key":          apiKey,
		"username":         usernames,
		"music":            music,
		"movies":           movies,
		"episodes":         map[string]any{"status_display_type": statusDisplay},
		"blacklist":        blacklist,
		"self_signed_cert": selfSigned,
		"show_simple":      showSimple,
		"append_prefix":    appendPrefix,
		"add_divider":      addDivider,
	}
}

func (w *ConfigWizard) promptDiscord() map[string]any {
	_, _ = fmt.Fprintln(w.out, "----------Discord----------")
	var appID any
	if v := w.prompt("Enter your discord application ID [Default: 1053747938519679018]: "); v != "" {
		appID = v
	}
	showPaused := w.Confirm("Do you want to show paused videos?", true)

	_, _ = fmt.Fprintln(w.out, "----------Buttons----------")
	var buttons any
	if w.Confirm("Do you want custom buttons?", false) {
		var list []map[string]string
		_, _ = fmt.Fprintln(w.out, "Enter 'dynamic' for both name and url to keep a button dynamic, or leave blank for no button.")
		for i := 1; i <= 2; i++ {
			_, _ = fmt.Fprintf(w.out, "Button %d/2\n", i)
			name := w.prompt("Choose what the button will show [Default: dynamic]: ")
			u := w.prompt("Choose where the button will direct to [Default: dynamic]: ")
			if name != "" && u != "" {
				list = append(list, map[string]string{"name": name, "url": u})
			}
		}
		buttons = list
	}
	return map[string]any{"application_id": appID, "buttons": buttons, "show_paused": showPaused}
}

func (w *ConfigWizard) promptImages() (imgur, catbox, images any) {
	_, _ = fmt.Fprintln(w.out, "----------Images----------")
	if !w.Confirm("Do you want images?", false) {
		return nil, nil, nil
	}
	imgurImages := w.Confirm("Do you want to use imgur for images?", false)
	catboxImages := false
	litterboxImages := false
	if imgurImages {
		imgur = map[string]string{"client_id": w.prompt("Enter your imgur client id: ")}
	} else if w.Confirm("Do you want to use catbox (permanent) for images?", false) {
		catboxImages = true
		if h := w.prompt("Enter your catbox userhash (optional, press enter to skip): "); h != "" {
			catbox = map[string]string{"userhash": h}
		}
	} else {
		litterboxImages = w.Confirm("Do you want to use litterbox (72h) for images?", false)
	}
	images = map[string]bool{
		"enable_images":    true,
		"imgur_images":     imgurImages,
		"catbox_images":    catboxImages,
		"litterbox_images": litterboxImages,
	}
	return imgur, catbox, images
}
