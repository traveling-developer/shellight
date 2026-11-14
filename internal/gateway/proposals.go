package gateway

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/NVIDIA/OpenShell/sdk/go/openshell/v1"
)

// PolicyProposal is a pending chunk of a sandbox's policy draft: a rule the
// gateway suggests after the sandbox's policy denied network requests.
type PolicyProposal struct {
	ID        string   // chunk ID
	Endpoints []string // host:port that was denied
	Binary    string   // the binary that made the request
	// Supersedes is the ID of the chunk this refined chunk replaces, else
	// empty.
	Supersedes string
	Created    time.Time
	// SecurityNotes are the gateway's security concerns about the proposed
	// rule, else empty.
	SecurityNotes string
	// ApplicationError is why the gateway cannot apply the proposed rule,
	// else empty.
	ApplicationError string
	// ReviewToken binds an approval to the proposal as this poll round
	// read it: the gateway refuses an approval with an outdated token.
	ReviewToken string
}

// attachProposals reads the pending policy proposals of each sandbox. If
// one read fails, no sandbox gets proposals.
func attachProposals(ctx context.Context, sdk v1.ClientInterface, sbs []Sandbox) error {
	all := make([][]PolicyProposal, len(sbs))
	for i, sb := range sbs {
		ps, err := fetchProposals(ctx, sdk, sb.Workspace, sb.Name)
		if err != nil {
			return err
		}
		all[i] = ps
	}
	for i := range sbs {
		sbs[i].Proposals = all[i]
	}
	return nil
}

// fetchProposals reads the pending draft chunks of a sandbox. A sandbox
// deleted since it was listed has none.
func fetchProposals(ctx context.Context, sdk v1.ClientInterface, workspace, name string) ([]PolicyProposal, error) {
	draft, err := sdk.Policy().GetDraft(ctx, workspace, name, v1.WithStatusFilter("pending"))
	if v1.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("policy draft of %s/%s: %w", workspace, name, err)
	}
	return proposals(draft.Chunks), nil
}

// proposals turns chunks into proposals, newest first; chunks created at
// the same time are sorted by ID, so that a poll round with the same chunks
// compares equal.
func proposals(chunks []v1.PolicyChunk) []PolicyProposal {
	var props []PolicyProposal
	for _, c := range chunks {
		prop := PolicyProposal{
			ID:               c.ID,
			Binary:           c.Binary,
			Supersedes:       c.SupersedesChunkID,
			Created:          c.CreatedAt,
			SecurityNotes:    strings.TrimSpace(c.SecurityNotes),
			ApplicationError: strings.TrimSpace(c.ApplicationError),
			ReviewToken:      c.ReviewToken,
		}
		if c.ProposedRule != nil {
			for _, ep := range c.ProposedRule.Endpoints {
				for _, p := range ep.Ports {
					prop.Endpoints = append(prop.Endpoints, net.JoinHostPort(ep.Host, strconv.FormatUint(uint64(p), 10)))
				}
			}
		}
		props = append(props, prop)
	}
	slices.SortFunc(props, func(a, b PolicyProposal) int {
		return cmp.Or(b.Created.Compare(a.Created), cmp.Compare(a.ID, b.ID))
	})
	return props
}

// Approve approves the policy proposal chunkID of a sandbox on the active
// gateway, with the review token of the poll round that showed it.
func Approve(ctx context.Context, workspace, sandbox, chunkID, reviewToken string) error {
	return onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		_, err := sdk.Policy().ApproveDraftChunk(ctx, workspace, sandbox, chunkID, reviewToken)
		return err
	})
}

// Reject rejects the policy proposal chunkID of a sandbox on the active
// gateway, without a reason.
func Reject(ctx context.Context, workspace, sandbox, chunkID string) error {
	return onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		return sdk.Policy().RejectDraftChunk(ctx, workspace, sandbox, chunkID, "")
	})
}

// onGateway runs do against the active gateway, read anew from the CLI
// config, within fetchTimeout.
func onGateway(ctx context.Context, do func(context.Context, v1.ClientInterface) error) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	sdk, err := connect(cfg)
	if err != nil {
		return err
	}
	defer sdk.Close()
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	return do(ctx, sdk)
}
