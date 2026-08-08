package engine

import (
	"fmt"
	"strings"

	"ai-agent-engine/models"
)

func (w *World) characterSection(npc *models.NPC, s Surroundings, memories []string) string {

	const maxVisibleInPrompt = 4
	visibleSummary := "No other entities are currently visible."
	if len(s.Descriptions) > 0 {
		descs := s.Descriptions
		omitted := 0
		if len(descs) > maxVisibleInPrompt {
			omitted = len(descs) - maxVisibleInPrompt
			descs = descs[:maxVisibleInPrompt]
		}
		visibleSummary = strings.Join(descs, "\n")
		if omitted > 0 {
			visibleSummary += fmt.Sprintf("\n(...and %d more farther away.)", omitted)
		}
	}

	memoryText := "I just arrived."
	if len(memories) > 0 {
		memoryText = strings.Join(memories, " ")
	}

	weaponInfo := "Unarmed (Using Base Attack)"
	if npc.Equipped != nil {
		weaponInfo = fmt.Sprintf("%s (Power: %d, Durability: %d/%d)", npc.Equipped.Name, npc.Equipped.Power, npc.Equipped.Durability, npc.Equipped.MaxDurability)
	}

	goalText := "None."
	if npc.GoalPosition != nil {
		goalText = fmt.Sprintf("Heading to [%d, %d]. Keep restating this in goal_coordinates every turn until you arrive.", npc.GoalPosition.X, npc.GoalPosition.Y)
	}

	personality := orDefault(npc.Personality, "Not strongly defined — improvise something consistent with your Background.")
	faction := orDefault(npc.Faction, "None in particular.")
	mood := orDefault(npc.CurrentMood, "Neutral.")

	relationships := "None recorded yet."
	if len(npc.Relationships) > 0 {
		relationships = strings.Join(npc.Relationships, " ")
	}
	likes := "Unspecified."
	if len(npc.Likes) > 0 {
		likes = strings.Join(npc.Likes, ", ")
	}
	dislikes := "Unspecified."
	if len(npc.Dislikes) > 0 {
		dislikes = strings.Join(npc.Dislikes, ", ")
	}
	secrets := "None."
	if len(npc.KnownSecrets) > 0 {
		secrets = strings.Join(npc.KnownSecrets, " ")
	}
	skillsText := "None — you fight with basic strikes."
	if len(npc.Skills) > 0 {
		skillsText = strings.Join(npc.Skills, ", ")
	}

	trustLines := "No opinions formed about anyone visible yet."
	if len(s.Descriptions) > 0 {
		var lines []string
		for _, other := range w.NPCs {
			if other.Name == npc.Name {
				continue
			}
			if w.distance(npc.Position, other.Position) > npc.VisionRadius {
				continue
			}
			trust, hasTrust := npc.Trust[other.Name]
			fear, hasFear := npc.Fear[other.Name]
			if !hasTrust && !hasFear {
				continue
			}
			lines = append(lines, fmt.Sprintf("- %s: trust %d/100, fear %d/100.", other.Name, trust, fear))
		}
		if len(lines) > 0 {
			trustLines = strings.Join(lines, "\n\t\t")
		}
	}

	dangerNote := ""
	if s.AdjacentMonster != nil {
		foeLabel := s.AdjacentMonster.Species
		if foeLabel == "" {
			foeLabel = s.AdjacentMonster.Name
		}
		if s.CurrentTile != nil && s.CurrentTile.IsSafeZone {

			dangerNote = fmt.Sprintf("\n\tℹ️ A %s is lurking just outside the barrier, but you're inside the "+
				"Free City — the Architects' magic keeps it from reaching you (and you can't attack it "+
				"either). No need to fight or flee; carry on with whatever else you were doing.\n", foeLabel)
		} else {
			dangerNote = fmt.Sprintf("\n\t⚠️ SURVIVAL OVERRIDE: a hostile %s is adjacent to you RIGHT NOW. "+
				"Ignore every other objective, conversation, or exploration goal this turn — your ONLY "+
				"acceptable actions are ATTACK or FLEE (DEFEND if you're bracing for a group fight). "+
				"Continuing to talk, explore, buy/sell, or wait while something is attacking you will get you killed.\n", foeLabel)
		}
	}

	if npc.NegotiationTicks >= 2 && npc.NegotiationPartner != "" {
		partnerStillHere := false
		for _, v := range s.VisibleNames {
			if v == npc.NegotiationPartner {
				partnerStillHere = true
				break
			}
		}
		if partnerStillHere {
			dangerNote += fmt.Sprintf("\n\t💬 You and %s have been going back and forth for %d turns now on the "+
				"same subject without anything actually being decided. This turn, either commit: whoever HAS "+
				"the item being discussed should use TRADE right now (it settles gold and item in one shot — "+
				"see TRADE's description), or clearly end the negotiation and move on to something else. "+
				"Don't just restate your position again.\n",
				npc.NegotiationPartner, npc.NegotiationTicks)
		}
	}

	if npc.PendingReplyFrom != "" {
		senderStillHere := false
		for _, v := range s.VisibleNames {
			if v == npc.PendingReplyFrom {
				senderStillHere = true
				break
			}
		}
		if senderStillHere {
			dangerNote += fmt.Sprintf("\n\t🗨️ %s said to you: \"%s\" — and you haven't replied. Consider "+
				"answering (a TALK back to %s) if it makes sense for your character, though you're free to "+
				"ignore it for good in-character reasons.\n", npc.PendingReplyFrom, npc.PendingReplyText, npc.PendingReplyFrom)
		} else {

			npc.PendingReplyFrom = ""
			npc.PendingReplyText = ""
		}
	}

	goldText := fmt.Sprintf("%d", npc.Gold)
	inventoryText := "Nothing extra — just what's equipped."
	if len(npc.Inventory) > 0 {
		names := make([]string, len(npc.Inventory))
		for i, it := range npc.Inventory {
			names[i] = it.Name
		}
		inventoryText = strings.Join(names, ", ")
	}

	merchantNote := "None nearby."
	for _, other := range w.NPCs {
		if !other.IsMerchant || w.distance(npc.Position, other.Position) > npc.VisionRadius {
			continue
		}
		var stock []string
		for _, it := range other.Shop {
			stock = append(stock, fmt.Sprintf("%s (%d gold)", it.Name, it.Price))
		}
		merchantNote = fmt.Sprintf("%s is nearby, selling: %s", other.Name, strings.Join(stock, ", "))
		break
	}

	return fmt.Sprintf(`You are %s, a %s.%s
	Personality: %s
	Faction: %s
	Current mood: %s
	Background: %s
	Objective: %s
	Current goal/errand: %s
	Relationships: %s
	Likes: %s | Dislikes: %s
	Secrets you're keeping (reveal only if you trust the listener enough — never assume you should share these): %s

	Stats: Level %d | HP: %d/%d | Base Attack: %d
	Weapon: %s
	Fighting style: %s
	Your special skills/techniques (name one via "skill" when you ATTACK, instead of a generic strike): %s

	Gold: %s
	Inventory (usable via SELL/USE): %s
	Nearby merchant: %s

	Current Location: [%d, %d] - Biome: %s. %s
	Safe Zone: %t (If true, you CANNOT attack here).
	Nearby landmarks: %s

	Relevant memories: %s
	Your opinion of those currently visible:
	%s
	Visible Entities:
	%s`,
		npc.Name, npc.Role, dangerNote, personality, faction, mood,
		npc.Background, npc.Objective, goalText, relationships, likes, dislikes, secrets,
		npc.Level, npc.HP, npc.MaxHP, npc.BaseAttack, weaponInfo, orDefault(npc.CombatStyle, "Unspecified."), skillsText,
		goldText, inventoryText, merchantNote,
		npc.Position.X, npc.Position.Y, s.CurrentTile.Biome, s.CurrentTile.Description, s.CurrentTile.IsSafeZone,
		orDefault(strings.Join(s.NearbyPOIs, "; "), "none in sight."),
		memoryText, trustLines, visibleSummary)
}

func (w *World) buildPrompt(npc *models.NPC, s Surroundings, memories []string) string {
	return fmt.Sprintf(`
	World Lore: %s

	%s

	%s

	If you're setting off toward a destination that will take more than one
	turn to reach (e.g. a city, a landmark), include it as goal_coordinates
	so you keep walking there automatically on quiet turns. Omit
	goal_coordinates once you no longer have an ongoing destination.

	Respond with ONLY JSON:
	{
		"internal_thought": "your reasoning",
		"action": "MOVE",
		"target_coordinates": [x, y],
		"goal_coordinates": [x, y],
		"target": "who you are addressing (TALK), attacking (ATTACK), or trading with (TRADE), or the merchant's name (BUY/SELL)",
		"dialogue": "words",
		"skill": "name of your technique, only when action is ATTACK",
		"item": "item name, for BUY/SELL/USE, or the item you're handing over for TRADE (optional)",
		"gold": 0
	}`, WorldLore, abilitiesContext(models.Abilities), w.characterSection(npc, s, memories))
}

type batchMember struct {
	npc          *models.NPC
	surroundings Surroundings
	memories     []string
}

func (w *World) buildBatchPrompt(members []batchMember) string {
	names := make([]string, len(members))
	for i, m := range members {
		names[i] = m.npc.Name
	}
	nameList := strings.Join(names, ", ")

	var sections strings.Builder
	for _, m := range members {
		fmt.Fprintf(&sections, "\n=== Character: %s ===\n%s\n", m.npc.Name, w.characterSection(m.npc, m.surroundings, m.memories))
	}

	return fmt.Sprintf(`
	World Lore: %s

	%s

	You are simultaneously roleplaying MULTIPLE characters who are all
	present together in the same scene right now: %s. Decide each one's
	action independently and in-character based on THEIR OWN personality,
	objective and opinions below — they are separate people, not a hive
	mind. Because you're writing all of them at once, feel free to have one
	character's dialogue actually respond to what another is about to say
	or do this turn — that's the point of deciding them together.
	%s

	If a character is setting off toward a destination that will take more
	than one turn to reach, include goal_coordinates for THAT character so
	they keep walking there automatically on quiet turns.

	Respond with ONLY a JSON object. Each key must be EXACTLY one of these
	character names: %s. Each value follows this schema:
	{
		"internal_thought": "their reasoning",
		"action": "MOVE",
		"target_coordinates": [x, y],
		"goal_coordinates": [x, y],
		"target": "who they are addressing (TALK), attacking (ATTACK), or trading with (TRADE), or the merchant's name (BUY/SELL)",
		"dialogue": "words",
		"skill": "name of their technique, only when action is ATTACK",
		"item": "item name, for BUY/SELL/USE, or the item they're handing over for TRADE (optional)",
		"gold": 0
	}`, WorldLore, abilitiesContext(models.Abilities), nameList, sections.String(), nameList)
}
