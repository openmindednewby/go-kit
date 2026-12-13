package main

import "github.com/openmindednewby/go-kit/sqlvet"

type fileChecker interface {
	CheckSQL(name string, src []byte) []sqlvet.Finding
	CheckGo(name string, src []byte) ([]sqlvet.Finding, error)
}

type checkers []fileChecker

func (cs checkers) CheckSQL(name string, src []byte) []sqlvet.Finding {
	var findings []sqlvet.Finding
	for _, c := range cs {
		findings = append(findings, c.CheckSQL(name, src)...)
	}
	return findings
}

func (cs checkers) CheckGo(name string, src []byte) ([]sqlvet.Finding, error) {
	var findings []sqlvet.Finding
	for _, c := range cs {
		found, err := c.CheckGo(name, src)
		if err != nil {
			return nil, err
		}
		findings = append(findings, found...)
	}
	return findings, nil
}
