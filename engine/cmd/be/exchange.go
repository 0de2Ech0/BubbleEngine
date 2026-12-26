package main

import (
	"fmt"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/repository/transfer"
)

func exchangeCommand(r *store.Repo, cmd string, args []string) (any, error) {
	if cmd == "deliveries" {
		if len(args) != 0 {
			return nil, fmt.Errorf("deliveries takes no arguments")
		}
		return transfer.DeliveryHistory(r)
	}
	if len(args) < 1 || args[0] == "" {
		return nil, fmt.Errorf("%s needs a baseline file", cmd)
	}
	file, opts := args[0], args[1:]
	if cmd == "receive" {
		if len(opts) == 0 || opts[0] == "" {
			return nil, fmt.Errorf("receive BASE FILE [--from SOURCE --sha256 DIGEST [--confirm CONFIRM]]")
		}
		q := transfer.ReceiveRequest{Baseline: file, File: opts[0]}
		for opts = opts[1:]; len(opts) > 0; opts = opts[2:] {
			if len(opts) < 2 || opts[1] == "" {
				return nil, fmt.Errorf("expected receive option and value")
			}
			flag, v := opts[0], opts[1]
			switch {
			case flag == "--from" && q.From == "":
				q.From = v
			case flag == "--sha256" && q.SHA256 == "":
				q.SHA256 = v
			case flag == "--confirm" && q.Confirm == "":
				q.Confirm = v
			default:
				return nil, fmt.Errorf("unexpected receive option %q", flag)
			}
		}
		return transfer.Receive(r, q)
	}
	q := transfer.BundleRequest{Baseline: file, Generator: release}
	for len(opts) > 0 {
		flag := opts[0]
		opts = opts[1:]
		if flag == "--all" && !q.Allow.All {
			q.Allow.All = true
			continue
		}
		if cmd == "baseline" && flag == "--empty" && !q.Allow.Empty {
			q.Allow.Empty = true
			continue
		}
		if len(opts) == 0 || opts[0] == "" {
			return nil, fmt.Errorf("missing value for %s", flag)
		}
		v := opts[0]
		opts = opts[1:]
		if cmd == "baseline" {
			if flag != "--have" {
				return nil, fmt.Errorf("baseline OUT (--all | --empty | --have REF ...)")
			}
			q.Allow.Refs = append(q.Allow.Refs, v)
			continue
		}
		switch {
		case flag == "--target" && q.Target == "":
			q.Target = v
		case flag == "--allow":
			q.Allow.Refs = append(q.Allow.Refs, v)
		case flag == "--out" && q.Out == "":
			q.Out = v
		case flag == "--confirm" && q.Confirm == "":
			q.Confirm = v
		case flag == "--history" && q.First == 0:
			a, b, ok := strings.Cut(v, ":")
			first, e1 := strconv.Atoi(a)
			last, e2 := strconv.Atoi(b)
			if !ok || e1 != nil || e2 != nil || first < 1 || last < first {
				return nil, fmt.Errorf("expected --history FIRST:LAST, starting at 1")
			}
			q.First, q.Last = first, last
		default:
			return nil, fmt.Errorf("unexpected bundle option %q", flag)
		}
	}
	if cmd == "baseline" {
		return transfer.Baseline(r, file, release, q.Allow)
	}
	if q.Target == "" {
		return nil, fmt.Errorf("bundle needs --target REF")
	}
	return transfer.Bundle(r, q)
}
