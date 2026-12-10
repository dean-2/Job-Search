export type FieldKind = 'text' | 'lines' | 'date' | 'number' | 'flag' | 'paragraph'
export type Field = readonly [name: string, label: string, kind?: FieldKind]

const dates: Field[] = [['start_date', 'Start date', 'date'], ['end_date', 'End date', 'date']]
const order: Field = ['sort_order', 'Sort order', 'number']
const highlights: Field = ['highlights', 'Highlights, one per line', 'lines']
const technologies: Field = ['technologies', 'Technologies, one per line', 'lines']

export const fields: Record<string, Field[]> = {
  candidate: [
    ['full_name', 'Full name'], ['email', 'Email'], ['phone', 'Phone'], ['location', 'Location'],
    ['links', 'Links, one per line', 'lines'], ['summary', 'Summary', 'paragraph'],
    ['target_roles', 'Target roles, one per line', 'lines'],
  ],
  education: [
    ['institution', 'Institution'], ['degree', 'Degree'], ['field_of_study', 'Field of study'],
    ...dates, ['gpa', 'GPA'], highlights, order,
  ],
  skills: [['name', 'Name'], ['category', 'Category'], ['proficiency', 'Proficiency']],
  experiences: [
    ['organization', 'Organization'], ['role', 'Role'], ['location', 'Location'],
    ['employment_type', 'Employment type'], ...dates, ['is_current', 'Current role', 'flag'],
    highlights, technologies, order,
  ],
  projects: [
    ['title', 'Title'], ['tagline', 'Tagline'], ['repo_url', 'Repository URL'], ['live_url', 'Live URL'],
    ...dates, technologies, ['summary', 'Summary', 'paragraph'], order,
  ],
  evidence: [
    ['claim_text', 'Claim'], ['metric_value', 'Metric'], ['evidence_type', 'Evidence type'],
    ['source_ref', 'Source reference'], ['verified', 'I verified this evidence', 'flag'],
  ],
  achievements: [
    ['title', 'Title'], ['issuer', 'Issuer'], ['achieved_at', 'Date achieved', 'date'],
    ['description', 'Description', 'paragraph'], ['proof_url', 'Proof URL'], order,
  ],
}
