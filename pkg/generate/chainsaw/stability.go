// Copyright Amazon.com Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may
// not use this file except in compliance with the License. A copy of the
// License is located at
//
//     http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
// express or implied. See the License for the specific language governing
// permissions and limitations under the License.

package chainsaw

import (
	"fmt"
	"sort"
	"strings"
)

// defaultReconcileWait is how long, in seconds, the stability check waits for
// each reconcile of a kind with no requeue period of its own. It covers the
// resync period test-infra's Chainsaw job starts the controller with, 30
// seconds. It's assert-stable.yaml's default for its wait binding.
const defaultReconcileWait = 90

// reconcileWaitMargin is how much longer than a kind's
// requeue_on_success_seconds the stability check waits for each reconcile.
const reconcileWaitMargin = 60

// reconcileWait returns how long, in seconds, the stability check waits for
// each reconcile of a kind whose requeue_on_success_seconds in generator.yaml
// is requeueOnSuccess. That period takes precedence over the controller's
// --reconcile-default-resync-seconds, so a kind with one longer than the
// default wait would never reconcile in time.
func reconcileWait(requeueOnSuccess int) int {
	if wait := requeueOnSuccess + reconcileWaitMargin; requeueOnSuccess > 0 && wait > defaultReconcileWait {
		return wait
	}
	return defaultReconcileWait
}

// stabilityStep returns the step checking a lifecycle test's resource has
// stopped changing, after its last update, or false if the inputs skip it.
// It catches a perpetual diff: a difference the controller finds on every
// reconcile, so it keeps calling update while the CR reports Synced. The AWS
// checks can't see one that leaves AWS as the spec says.
func (g *generator) stabilityStep(name string) (step, bool) {
	if reason, ok := g.in.Skip.Stability[name]; ok {
		g.report.SkippedStability = append(g.report.SkippedStability, name+": "+strings.TrimSpace(reason))
		sort.Strings(g.report.SkippedStability)
		return step{}, false
	}
	bindings := []binding{{Name: "controller", Value: "ack-" + g.opts.Service + "-controller"}}
	// Only a kind with a requeue period of its own needs a longer wait than
	// the template's default
	if wait := reconcileWait(g.requeueOnSuccess); wait != defaultReconcileWait {
		bindings = append(bindings, binding{Name: "wait", Value: wait})
	}
	return g.useStep("check-stable", "", "assert-stable.yaml", bindings...), true
}

// checkStabilitySkips fails on a skip.stability name that isn't a lifecycle
// test, which would otherwise skip nothing and go unnoticed. The adoption test
// has no stability check to skip.
func (g *generator) checkStabilitySkips(tests []test) error {
	lifecycles := map[string]bool{}
	var names []string
	for _, t := range tests {
		name := strings.TrimPrefix(t.Metadata.Name, g.opts.NamePrefix)
		if strings.HasSuffix(name, "-adoption") {
			continue
		}
		lifecycles[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range sortedStringKeys(g.in.Skip.Stability) {
		if !lifecycles[name] {
			return fmt.Errorf(
				"inputs skip.stability %q isn't one of this resource's lifecycle tests (%s)",
				name, strings.Join(names, ", "),
			)
		}
	}
	return nil
}
