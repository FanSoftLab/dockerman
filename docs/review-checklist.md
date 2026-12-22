# Documentation Review Checklist

Based on ISO/IEC/IEEE 26514:2022 and ASD-STE100 principles.

Mark each item as:
- **PASS**: Verified and acceptable
- **FAIL**: Confirmed defect
- **N/A**: Not applicable
- **UNVERIFIED**: Insufficient evidence

---

## A. Audience and Tasks

- [ ] Target audience identified (operators: DevOps, SRE, developers)
- [ ] User goals clear for each document
- [ ] Prerequisite knowledge appropriate
- [ ] Required tasks covered
- [ ] Important user questions answered

## B. Accuracy

- [ ] Product behavior matches implementation or authoritative evidence
- [ ] Commands, parameters, options, defaults verified
- [ ] UI labels match current product version
- [ ] Examples use valid syntax and realistic values
- [ ] Assumptions not presented as facts
- [ ] Limitations and compatibility requirements accurate

## C. Completeness

- [ ] Prerequisites and permissions documented where needed
- [ ] Required inputs and conditions clear
- [ ] Procedures include all necessary actions
- [ ] Expected results described where useful
- [ ] Errors and recovery steps covered where relevant
- [ ] Important warnings and exceptions included

## D. Structure

- [ ] Headings describe content accurately
- [ ] Topics have clear primary purpose
- [ ] Conceptual, procedural, reference content distinguishable
- [ ] Information follows logical order
- [ ] Navigation and cross-references useful
- [ ] Repetition and contradictions minimized

## E. Language and Terminology (ASD-STE100)

- [ ] Terms used consistently (per GLOSSARY.md)
- [ ] Sentences clear and unambiguous
- [ ] Procedure sentences ≤20 words
- [ ] Descriptive sentences ≤25 words
- [ ] Paragraphs ≤6 sentences
- [ ] Noun clusters ≤3 words
- [ ] Abbreviations and technical terms explained when needed
- [ ] UI labels and identifiers preserved accurately
- [ ] Placeholders and variables unchanged
- [ ] Active voice for procedures
- [ ] Imperative mood for steps
- [ ] Concrete wording (no "some issue", "appropriate handling")
- [ ] Conditions stated before actions
- [ ] One main idea per sentence

## F. Usability and Accessibility

- [ ] Procedures easy to follow
- [ ] Steps in correct order
- [ ] Tables and illustrations improve comprehension
- [ ] Links have descriptive labels
- [ ] Online content easy to scan and search

## G. Maintenance

- [ ] Applicable product version clear
- [ ] Changed features have corresponding documentation updates
- [ ] Examples and screenshots current
- [ ] Reused content remains valid in context
- [ ] Known unresolved issues recorded

## H. Evidence and Validation

- [ ] Material claims have identifiable evidence
- [ ] Commands and examples tested where feasible
- [ ] Links and references checked where feasible
- [ ] Test results distinguish passed, failed, untested
- [ ] Formal compliance not claimed without valid assessment

---

## Review Summary

Report:
1. Overall assessment
2. Critical and high-severity findings
3. Medium- and low-severity findings
4. Unverified claims
5. Recommended corrections
6. Validation performed and remaining limitations

---

## Severity Definitions

- **Critical**: Misleading or missing information that can cause serious harm, major data loss, or severe operational failure
- **High**: Error that blocks an important task or materially misleads users
- **Medium**: Missing context, unclear instructions, or significant usability issue
- **Low**: Minor wording, formatting, consistency, or navigation improvements

Assign severity based on actual context and consequences. Do not label stylistic preferences as factual defects.
