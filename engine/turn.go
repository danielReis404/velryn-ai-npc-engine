package engine

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"sync"
	"time"

	"ai-agent-engine/models"
)

type TurnIntent struct {
	Actor  *models.NPC
	Action models.AgentAction

	Source string
}

type pendingThought struct {
	npc *models.NPC
	s   Surroundings
}

func (w *World) RunTurn(ctx context.Context, turnNumber int) {
	w.currentTurn = turnNumber
	fmt.Printf("\n=================== WORLD TICK %d ===================\n", turnNumber)

	var intentQueue []TurnIntent
	var needsAI []pendingThought

	for _, npc := range w.NPCs {
		immediate, s, needsThink := w.classifyNPC(npc)
		if !needsThink {
			intentQueue = append(intentQueue, *immediate)
			continue
		}
		needsAI = append(needsAI, pendingThought{npc: npc, s: s})
	}

	parent := make([]int, len(needsAI))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	mutuallyVisible := func(a, b pendingThought) bool {
		for _, name := range a.s.VisibleNames {
			if name == b.npc.Name {
				return true
			}
		}
		for _, name := range b.s.VisibleNames {
			if name == a.npc.Name {
				return true
			}
		}
		return false
	}
	for i := range needsAI {
		for j := i + 1; j < len(needsAI); j++ {
			if mutuallyVisible(needsAI[i], needsAI[j]) {
				union(i, j)
			}
		}
	}

	groups := make(map[int][]batchMember)
	for i, p := range needsAI {
		root := find(i)
		situation := w.describeSituation(p.s)
		groups[root] = append(groups[root], batchMember{
			npc: p.npc, surroundings: p.s,
			memories: w.recallMemories(ctx, p.npc, situation),
		})
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, members := range groups {
		wg.Add(1)
		go func(members []batchMember) {
			defer wg.Done()
			var results []TurnIntent
			if len(members) == 1 {
				m := members[0]
				action, source := w.decideAction(ctx, m.npc, m.surroundings, m.memories)
				results = []TurnIntent{{Actor: m.npc, Action: action, Source: source}}
			} else {
				results = w.decideGroup(ctx, members)
			}
			mu.Lock()
			intentQueue = append(intentQueue, results...)
			mu.Unlock()
		}(members)
	}
	wg.Wait()

	for _, intent := range intentQueue {
		w.resolveIntent(ctx, intent)
	}

	w.applyRegeneration()
	w.SpawnMonsters(3)
}

func (w *World) applyRegeneration() {
	for _, npc := range w.NPCs {
		if !npc.IsLLM || npc.HP <= 0 || npc.HP >= npc.MaxHP {
			continue
		}
		npc.TicksSinceLastHit++
		if npc.TicksSinceLastHit < 2 {
			continue
		}
		heal := npc.MaxHP / 10
		if heal < 1 {
			heal = 1
		}
		npc.HP += heal
		if npc.HP > npc.MaxHP {
			npc.HP = npc.MaxHP
		}
	}
}

func (w *World) classifyNPC(npc *models.NPC) (immediate *TurnIntent, s Surroundings, needsThink bool) {

	if npc.IsMerchant {
		return &TurnIntent{Actor: npc, Action: models.AgentAction{InternalThought: "tending the shop", Action: "WAIT"}, Source: "scripted"}, Surroundings{}, false
	}
	if !npc.IsLLM {
		return &TurnIntent{Actor: npc, Action: w.getScriptedAction(npc), Source: "scripted"}, Surroundings{}, false
	}

	s = w.scanSurroundings(npc)

	monsterIsThreat := s.AdjacentMonster != nil && (s.CurrentTile == nil || !s.CurrentTile.IsSafeZone)

	if monsterIsThreat {

		lowHP := npc.HP*2 <= npc.MaxHP
		if lowHP || !s.NearbyAINPC {
			return &TurnIntent{Actor: npc, Action: w.decideMonsterEncounter(npc, s.AdjacentMonster), Source: "instinct"}, s, false
		}
	}

	signature := w.signature(npc, s)
	npc.TicksSinceThink++
	unchanged := signature == npc.LastSignature

	if npc.HeartbeatTicks == 0 {

		npc.HeartbeatTicks = w.heartbeatTicks + rand.Intn(7) - 3
		if npc.HeartbeatTicks < 2 {
			npc.HeartbeatTicks = 2
		}
	}
	heartbeatDue := npc.TicksSinceThink >= npc.HeartbeatTicks
	if monsterIsThreat {

		heartbeatDue = true
	}

	if !s.NearbyAINPC && !heartbeatDue {
		return &TurnIntent{Actor: npc, Action: w.followGoal(npc), Source: "routine"}, s, false
	}

	if s.NearbyAINPC && unchanged && !heartbeatDue {
		return &TurnIntent{Actor: npc, Action: w.followGoal(npc), Source: "routine"}, s, false
	}

	npc.LastSignature = signature
	npc.TicksSinceThink = 0
	return nil, s, true
}

func (w *World) decideAction(ctx context.Context, npc *models.NPC, s Surroundings, memories []string) (models.AgentAction, string) {
	prompt := w.buildPrompt(npc, s, memories)

	w.waitForAITurn()
	action, providerName, err := w.Brain.Decide(ctx, prompt)
	if err != nil {
		log.Printf("[%s] every AI provider failed (%v) - falling back to instinct", npc.Name, err)
		if s.AdjacentMonster != nil {
			return w.decideMonsterEncounter(npc, s.AdjacentMonster), "instinct"
		}
		return w.followGoal(npc), "routine"
	}

	npc.LastProvider = providerName
	if len(action.GoalCoordinates) == 2 {
		npc.GoalPosition = &models.Position{X: action.GoalCoordinates[0], Y: action.GoalCoordinates[1]}
	}
	return action, "ai"
}

func (w *World) decideGroup(ctx context.Context, members []batchMember) []TurnIntent {
	prompt := w.buildBatchPrompt(members)

	w.waitForAITurn()
	actions, providerName, err := w.Brain.DecideBatch(ctx, prompt)
	if err != nil {
		log.Printf("[group of %d: %s] every AI provider failed (%v) - falling back to instinct for each", len(members), groupNames(members), err)
		var out []TurnIntent
		for _, m := range members {
			if m.surroundings.AdjacentMonster != nil {
				out = append(out, TurnIntent{Actor: m.npc, Action: w.decideMonsterEncounter(m.npc, m.surroundings.AdjacentMonster), Source: "instinct"})
			} else {
				out = append(out, TurnIntent{Actor: m.npc, Action: w.followGoal(m.npc), Source: "routine"})
			}
		}
		return out
	}

	var out []TurnIntent
	for _, m := range members {
		action, ok := actions[m.npc.Name]
		if !ok {
			log.Printf("[%s] missing from batch response (group of %d) — falling back to routine for this member only", m.npc.Name, len(members))
			out = append(out, TurnIntent{Actor: m.npc, Action: w.followGoal(m.npc), Source: "routine"})
			continue
		}
		m.npc.LastProvider = providerName
		if len(action.GoalCoordinates) == 2 {
			m.npc.GoalPosition = &models.Position{X: action.GoalCoordinates[0], Y: action.GoalCoordinates[1]}
		}
		out = append(out, TurnIntent{Actor: m.npc, Action: action, Source: "ai-batch"})
	}
	return out
}

func groupNames(members []batchMember) string {
	names := make([]string, len(members))
	for i, m := range members {
		names[i] = m.npc.Name
	}
	return strings.Join(names, ", ")
}

func (w *World) waitForAITurn() {
	w.aiPaceMu.Lock()
	wait := time.Until(w.lastAICall.Add(w.aiPaceGap))
	if wait < 0 {
		wait = 0
	}
	w.lastAICall = time.Now().Add(wait)
	w.aiPaceMu.Unlock()

	if wait > 0 {
		time.Sleep(wait)
	}
}
