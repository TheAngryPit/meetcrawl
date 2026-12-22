package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
)

func runCoverage(ctx context.Context, w io.Writer, flags GlobalFlags) error {
	c, _, err := config.Load(flags.ConfigPath)
	if err != nil {
		return reportError(w, flags, err)
	}
	report, err := recovery.ReadCoverage(ctx, c)
	if err != nil {
		return reportError(w, flags, err)
	}
	if flags.JSON {
		return writeEnvelope(w, report)
	}
	fmt.Fprintf(w, "Local coverage · index %s", report.IndexState)
	if report.IndexedMeetings != nil {
		fmt.Fprintf(w, " · %d meetings", *report.IndexedMeetings)
	}
	fmt.Fprintln(w, "\nLast sync shows captured/listed records in the last successful run. Provider totals are unknown.")
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "Source\tArchive\tRecords\tArtifacts\tOriginals\tIndexed\tLast sync")
	for _, p := range report.Providers {
		fmt.Fprintf(t, "%s\t%s\t", p.Source, p.ArchiveState)
		if p.Local == nil {
			fmt.Fprintln(t, "-\t-\t-\t-\t-")
			continue
		}
		c := p.Local
		originals, indexed, last := "-", "-", "-"
		if o := c.Originals; o != nil {
			originals = strconv.Itoa(o.Rows)
			if o.Invalid+o.Missing+o.Ambiguous > 0 {
				originals += "*"
			}
		}
		if i := p.Index; i != nil && i.Matched != nil {
			indexed = strconv.Itoa(*i.Matched)
		}
		if r := c.LastSync; r != nil {
			last = fmt.Sprintf("%d/%d", r.Captured, r.Listed)
		}
		fmt.Fprintf(t, "%d\t%d\t%s\t%s\t%s\n", c.Records, c.Artifacts, originals, indexed, last)
	}
	if err := t.Flush(); err != nil {
		return err
	}
	for _, p := range report.Providers {
		scan := p.FileScan
		if scan.Reason != "" {
			fmt.Fprintf(w, "%s: files %s (%s)\n", p.Source, scan.State, scan.Reason)
		}
		if p.Local == nil {
			if p.Index != nil && p.Index.Links > 0 {
				fmt.Fprintf(w, "%s: %d indexed links without a readable archive\n", p.Source, p.Index.Links)
			}
			continue
		}
		if o := p.Local.Originals; o != nil && (o.Invalid+o.Missing+o.Ambiguous > 0) {
			fmt.Fprintf(w, "* %s: %d invalid originals, %d artifacts missing a matching original, %d with multiple candidates\n", p.Source, o.Invalid, o.Missing, o.Ambiguous)
		}
		if valid := p.Local.CurrentStateValid; valid != nil && !*valid {
			fmt.Fprintf(w, "%s: current transcript state mismatch\n", p.Source)
		}
		if n := p.Local.InvalidRevisions; n > 0 {
			fmt.Fprintf(w, "%s: %d invalid transcript revisions\n", p.Source, n)
		}
		if inv := p.Local.Inventory; inv != nil && inv.Missing > 0 {
			fmt.Fprintf(w, "%s: %d of %d transcript inventory entries missing\n", p.Source, inv.Missing, inv.Expected)
		}
		if n := p.Local.PendingTranscripts; n > 0 {
			fmt.Fprintf(w, "%s: %d pending transcripts from an interrupted backfill\n", p.Source, n)
		}
		if r := p.Local.Reconciliation; r != nil {
			if r.State == "complete" {
				fmt.Fprintf(w, "%s: %d observed records, %d retained records outside the last successful sync\n", p.Source, r.ObservedRecords, r.RetainedRecords)
			} else {
				fmt.Fprintf(w, "%s: reconciliation unknown (%s)\n", p.Source, r.Reason)
			}
		}
		if r := p.Local.LastSync; r != nil && r.Listed > r.Captured {
			fmt.Fprintf(w, "%s: %d without a transcript, %d empty, %d unsupported\n", p.Source, r.NoTranscript, r.Empty, r.Unsupported)
		}
		if f := p.Local.Files; f != nil {
			fmt.Fprintf(w, "%s: %d file captures, %d distinct objects, %d verified bytes, %d invalid objects\n", p.Source, f.Captures, f.Objects, f.VerifiedBytes, f.Invalid)
			if n := f.Captures - f.MetadataVerified; n > 0 {
				fmt.Fprintf(w, "%s: %d file captures without a metadata check\n", p.Source, n)
			}
			if f.LastSync != nil {
				printFileReport(w, *f.LastSync)
				if f.LastSync.Tracked {
					fmt.Fprintf(w, "%s: %d distinct file captures in the latest attempt, %d retained from earlier attempts\n", p.Source, f.Observed, f.Retained)
				} else {
					fmt.Fprintf(w, "%s: file membership unknown for older scan\n", p.Source)
				}
			}
		}
		if i := p.Index; i != nil && i.Stale != nil && (*i.Stale+*i.Unindexed+*i.Orphaned) > 0 {
			fmt.Fprintf(w, "%s: %d stale links, %d unindexed artifacts, %d orphaned links\n", p.Source, *i.Stale, *i.Unindexed, *i.Orphaned)
		}
	}
	return nil
}
