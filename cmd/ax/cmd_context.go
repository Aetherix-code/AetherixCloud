package main

import (
	"fmt"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func contextCmd() *cobra.Command {
	c := &cobra.Command{Use: "context", Short: "Manage cluster contexts"}
	var url, token, ca, sni string
	var insecure bool
	add := &cobra.Command{
		Use: "add NAME", Short: "Add (or replace) a context and make it current", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			var caPEM string
			if ca != "" {
				b, err := os.ReadFile(ca)
				if err != nil {
					return err
				}
				caPEM = string(b)
			}
			cfg.Contexts[args[0]] = &Context{URL: url, Token: token, CAPEM: caPEM, Insecure: insecure, ServerName: sni}
			cfg.Current = args[0]
			return cfg.save()
		},
	}
	add.Flags().StringVar(&url, "url", "", "API URL (https://host:8443)")
	add.Flags().StringVar(&token, "token", "", "API token")
	add.Flags().StringVar(&ca, "ca", "", "cluster CA PEM file (pin)")
	add.Flags().BoolVar(&insecure, "insecure", false, "skip TLS verification")
	add.Flags().StringVar(&sni, "server-name", "", "TLS server name override")
	_ = add.MarkFlagRequired("url")
	use := &cobra.Command{Use: "use NAME", Short: "Switch the current context", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		if _, ok := cfg.Contexts[args[0]]; !ok {
			return fmt.Errorf("unknown context %q", args[0])
		}
		cfg.Current = args[0]
		return cfg.save()
	}}
	ls := &cobra.Command{Use: "ls", Short: "List contexts", RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		var names []string
		for n := range cfg.Contexts {
			names = append(names, n)
		}
		sort.Strings(names)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "CURRENT\tNAME\tURL")
		for _, n := range names {
			cur := ""
			if n == cfg.Current {
				cur = "*"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", cur, n, cfg.Contexts[n].URL)
		}
		return tw.Flush()
	}}
	c.AddCommand(add, use, ls)
	return c
}
