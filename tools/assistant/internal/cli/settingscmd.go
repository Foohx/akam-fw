package cli

import (
	"fmt"

	"github.com/Foohx/akam-fw/tools/assistant/internal/prefs"
)

// prefStore is the settings file of this computer (in the state folder, shared by every camera).
func (a *App) prefStore() prefs.Store {
	return prefs.Store{Dir: a.Cams.Base, Dry: a.UI.Dry()}
}

// cmdAssistantSettings is `assistant-settings [show | set KEY VALUE | reset KEY]`: the assistant's own settings.
func (a *App) cmdAssistantSettings(args []string) error {
	st := a.prefStore()
	word := "show"
	if len(args) > 0 {
		word = args[0]
	}
	switch {
	case word == "show" && len(args) <= 1:
		for _, k := range prefs.Keys() {
			v, _ := st.Get(k.Key)
			a.UI.Say(fmt.Sprintf("  %-16s %-5s (default %s; %s)", k.Key, v, k.Default, k.Allowed))
		}
		return nil
	case word == "set" && len(args) == 3:
		if err := st.Set(args[1], args[2]); err != nil {
			return a.UI.Fail("assistant-settings: "+err.Error()+".", "see "+Prog+" help for the settings and their values.")
		}
		v, _ := prefs.Normalize(args[1], args[2])
		if a.UI.Dry() {
			a.UI.Say("  WOULD set " + args[1] + " to " + v + " (rehearsal: nothing written)")
			return nil
		}
		a.UI.Say("  " + args[1] + " is now " + v)
		return nil
	case word == "reset" && len(args) == 2:
		if err := st.Reset(args[1]); err != nil {
			return a.UI.Fail("assistant-settings: "+err.Error()+".", "see "+Prog+" help for the settings.")
		}
		if a.UI.Dry() {
			a.UI.Say("  WOULD reset " + args[1] + " (rehearsal: nothing written)")
			return nil
		}
		a.UI.Say("  " + args[1] + " is back to its default")
		return nil
	}
	return usageErr("akam: assistant-settings takes: show, set KEY VALUE, or reset KEY")
}
