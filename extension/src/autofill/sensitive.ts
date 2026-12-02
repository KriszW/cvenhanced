// The autofill script's own check for sensitive questions (D-17), next to the backend's: a field
// the plan would fill is still left alone when this check calls it sensitive (defence in depth).
// The word lists follow the backend's classifier (autofill/domain/sensitive.go) in English,
// Hungarian and German, and lean the same way: a field wrongly taken for a sensitive one is only
// left for the owner to fill.
import type { FormField } from '../shared/autofill';
import { anyMatch, attrWords, fold, patterns, words, type Pattern } from './text';

export type SensitiveCategory =
  | 'gender'
  | 'pronouns'
  | 'ethnicity'
  | 'disability'
  | 'veteran'
  | 'sexual_orientation'
  | 'religion'
  | 'age'
  | 'marital_status'
  | 'family'
  | 'health'
  | 'criminal_record'
  | 'union_membership'
  | 'political_opinion'
  | 'self_identification';

const RULES: [SensitiveCategory, Pattern[]][] = [
  ['gender', patterns('gender*', 'sex', '=nem', '=neme', '=nemed', '=a nemed', 'nemi identitas', 'nemi hovatartozas',
    'geschlecht*', 'salutation', 'anrede', 'megszolitas', 'honorific*', 'transgender*', 'gender identity')],
  ['pronouns', patterns('pronoun*', 'pronomen', 'nevmas*')],
  ['age', patterns('age', '=alter', '=ihr alter', 'alter in jahren', '=kor', '=korod', 'eletkor*', 'birth*', 'dob',
    'date of birth', 'szuletes*', 'szuletesi*', 'geburt*', 'how old', 'years old', 'over 18', 'at least 18', '18 or older',
    'legal age', 'nagykoru*', 'volljahrig*', '=jahrgang')],
  ['ethnicity', patterns('race', 'races', 'racial', 'ethnic*', 'hispanic*', 'latino*', 'latina', 'latinx', 'latine',
    'national origin', 'nemzetiseg*', 'etnikai*', 'etnikum*', 'szarmazas*', 'rasse', 'herkunft*', 'abstammung*', 'caste',
    'indigenous', 'aboriginal', 'first nations', 'torres strait', 'tribal', 'tribe')],
  ['disability', patterns('disab*', 'handicap*', 'impairment*', 'accommodation*', 'fogyatekos*',
    'megvaltozott munkakepesseg*', 'behinderung*', 'schwerbehinder*', 'gleichgestellt*')],
  ['veteran', patterns('veteran*', 'militar*', 'armed forces', '=army', 'navy', 'air force', 'marine corps', 'national guard',
    'reservist*', 'service member', 'servicemember*', 'uniformed service*', 'katonai*', 'katonasag*', 'honved*',
    'sorkatona*', 'wehrdienst*', 'bundeswehr', 'zivildienst*')],
  ['sexual_orientation', patterns('sexual*', 'lgbt*', 'queer', 'heterosexual*', 'homosexual*', 'bisexual*', 'szexualis*',
    'iranyultsag*', 'sexuelle*')],
  ['religion', patterns('religion*', 'religious', 'religios*', 'faith', 'vallas*', 'felekezet*', 'konfession*',
    'glaubensbekenntnis*', 'glaubensrichtung*', 'glaubenszugehorigkeit*')],
  ['marital_status', patterns('marital*', 'married', 'marriage', 'spouse*', 'husband', 'wife', 'civil partnership',
    'domestic partner*', 'maiden name', 'csaladi allapot*', 'hazas*', 'feleseg*', 'familienstand*', 'verheiratet',
    'ehepartner*', 'ehegatt*', 'zivilstand*', 'lebenspartner*')],
  ['family', patterns('family status', 'family situation', 'familiare situation', 'have children', 'any children',
    'number of children', 'how many children', 'your children', '=children', 'dependants', 'dependents', 'pregnan*',
    'maternity', 'paternity', 'parental leave', 'family planning', 'gyermekek szama', 'gyermekeid szama', 'van gyermek*',
    'gyermeke van*', '=gyermekek', 'gyerekek szama', 'van gyerek*', 'terhes*', 'eltartott*', '=kinder',
    'anzahl der kinder', 'kinderanzahl', 'schwanger*', 'mutterschutz', 'elternzeit')],
  ['health', patterns('health condition*', 'health status', 'health issue*', 'health problem*', 'state of health',
    'health information', 'health history', 'medical condition*', 'medical history', 'medical information',
    'medical record*', 'illness*', 'disease*', 'mental health', 'vaccinat*', 'covid*', 'blood type', 'genetic*',
    'biometric*', 'sick*', 'egeszsegi*', 'betegseg*', 'orvosi alkalmassag*', 'oltas*', 'oltott*', 'gesundheitszustand*',
    'gesundheitliche*', 'krankheit*', 'erkrankung*', 'impf*')],
  ['criminal_record', patterns('criminal*', 'convict*', 'felon*', 'misdemeanor*', 'misdemeanour*', 'offence*', 'offense*',
    'arrest*', 'background check*', 'police record*', 'police certificate', 'good conduct', 'erkolcsi*', 'buntet*',
    'priusz*', 'vorstraf*', 'vorbestraft*', 'fuhrungszeugnis*', 'strafregister*', 'strafrecht*')],
  ['union_membership', patterns('trade union*', 'labor union*', 'labour union*', 'union member*', 'union membership',
    'szakszervezet*', 'gewerkschaft*')],
  ['political_opinion', patterns('political*', 'politikai*', 'politisch*', 'party member*', 'parttag*',
    'parteimitglied*', 'parteizugehorigkeit*')],
];

const SELF_IDENTIFICATION = patterns('self identif*', 'self identify', 'voluntary self*', 'voluntary disclosure*',
  'equal employment', 'equal opportunit*', '=eeo', 'eeo*', 'eeoc', 'ofccp', 'affirmative action', 'diversity*',
  'demographic*', 'inclusion survey', 'eselyegyenloseg*', 'sokszinuseg*', 'chancengleichheit*', 'diversitat*', 'vielfalt*');

const SENSITIVE_AUTOCOMPLETE: Record<string, SensitiveCategory> = {
  sex: 'gender',
  'honorific-prefix': 'gender',
  bday: 'age',
  'bday-day': 'age',
  'bday-month': 'age',
  'bday-year': 'age',
};

interface OptionRule {
  category: SensitiveCategory;
  /** One option containing such a phrase is enough. */
  decisive: Pattern[];
  /** Two options that are exactly such a phrase are needed (or one and a decline option). */
  weak: Pattern[];
  withDecline: boolean;
}

const OPTION_RULES: OptionRule[] = [
  { category: 'pronouns', decisive: patterns('he him', 'she her', 'they them', 'ze zir', 'xe xem', 'he his', 'she hers'), weak: [], withDecline: false },
  {
    category: 'gender',
    decisive: patterns('non binary', 'nonbinary', 'genderqueer', 'gender fluid', 'genderfluid', 'agender', 'two spirit', 'transgender*', 'intersex'),
    weak: patterns('=male', '=female', '=man', '=woman', '=men', '=women', '=ferfi', '=mannlich', '=weiblich', '=divers', '=herr',
      '=frau', '=mr', '=mrs', '=ms', '=miss', '=mx', '=a man', '=a woman', '=trans'),
    withDecline: true,
  },
  {
    category: 'ethnicity',
    decisive: patterns('two or more races', 'hispanic or latino', 'native hawaiian', 'pacific islander', 'american indian',
      'alaska native', 'african american', 'middle eastern'),
    weak: patterns('=white', '=black', '=asian', '=hispanic', '=latino', '=caucasian', '=roma', '=cigany', '=feher', '=weiss'),
    withDecline: false,
  },
  { category: 'veteran', decisive: patterns('veteran*', 'military'), weak: [], withDecline: false },
  { category: 'disability', decisive: patterns('disab*', 'fogyatekos*', 'behinderung*', 'schwerbehinder*'), weak: [], withDecline: false },
  {
    category: 'sexual_orientation',
    decisive: patterns('heterosexual*', 'homosexual*', 'bisexual*', 'asexual*', 'pansexual*', 'lesbian*'),
    weak: patterns('=straight', '=gay', '=queer'),
    withDecline: false,
  },
  {
    category: 'religion',
    decisive: [],
    weak: patterns('=christian', '=catholic', '=protestant', '=muslim', '=islam', '=jewish', '=hindu', '=buddhist', '=sikh',
      '=atheist', '=agnostic', '=kereszteny', '=katolikus', '=reformatus', '=evangelikus', '=zsido', '=muszlim', '=ateista',
      '=christlich', '=evangelisch', '=katholisch', '=judisch', '=muslimisch', '=konfessionslos'),
    withDecline: false,
  },
  {
    category: 'marital_status',
    decisive: patterns('domestic partnership', 'civil partnership'),
    weak: patterns('=married', '=single', '=divorced', '=widowed', '=separated', '=hazas', '=egyedulallo', '=elvalt', '=ozvegy',
      '=verheiratet', '=ledig', '=geschieden', '=verwitwet'),
    withDecline: false,
  },
];

const DECLINE = patterns('decline to self identify', 'decline to answer', 'decline to state', 'don t wish to answer',
  'do not wish to answer', 'prefer not to say', 'prefer not to answer', 'prefer not to disclose', 'choose not to disclose',
  'i choose not to', 'nem kivanok nyilatkozni', 'nem kivanom megadni', 'nem szeretnem megadni', 'keine angabe*',
  'mochte ich nicht angeben', 'nicht angeben');

const IDENTITY = patterns('identify', 'identity', 'self', 'voluntary', 'demographic*', 'identitas*', 'identitat*');

/** A heading this short names its section's topic ("Veteran status"). */
const MAX_TOPIC_HEADING_WORDS = 5;

function categoryOf(...texts: string[][]): SensitiveCategory | null {
  for (const text of texts) {
    if (text.length === 0) continue;
    for (const [category, list] of RULES) if (anyMatch(list, text)) return category;
  }
  return null;
}

function categoryOfOptions(field: FormField): SensitiveCategory | null {
  const options = field.options ?? [];
  if (options.length === 0) return null;
  let decline = false;
  const labels: string[][] = [];
  for (const o of options) {
    const text = words(o.label);
    const optionWords = text.length > 0 ? text : words(o.value);
    if (anyMatch(DECLINE, optionWords)) decline = true;
    labels.push(optionWords);
  }
  for (const rule of OPTION_RULES) {
    let weak = 0;
    for (const [i, text] of labels.entries()) {
      if (anyMatch(rule.decisive, text)) return rule.category;
      const hungarianWoman = rule.category === 'gender' && options[i]?.label.trim().replace(/[.:*]+$/, '').toLowerCase() === 'nő';
      if (anyMatch(rule.weak, text) || hungarianWoman) weak++;
    }
    if (weak >= 2 || (weak >= 1 && decline && rule.withDecline)) return rule.category;
  }
  if (decline && [field.label, field.aria_label ?? '', field.help_text ?? ''].some((t) => anyMatch(IDENTITY, words(t)))) {
    return 'self_identification';
  }
  return null;
}

/** The sensitive category of a field, or null when it is an ordinary question. */
export function sensitiveCategory(field: FormField): SensitiveCategory | null {
  for (const part of fold(field.autocomplete_attr ?? '').split(/\s+/)) {
    const category = SENSITIVE_AUTOCOMPLETE[part];
    if (category !== undefined) return category;
  }
  const own = [words(field.label), words(field.aria_label ?? ''), words(field.placeholder ?? ''), attrWords(field.name ?? ''), attrWords(field.id_attr ?? '')];
  const byWords = categoryOf(...own);
  if (byWords !== null) return byWords;
  const byOptions = categoryOfOptions(field);
  if (byOptions !== null) return byOptions;
  const section = words(field.section_heading ?? '');
  if (section.length <= MAX_TOPIC_HEADING_WORDS) {
    const bySection = categoryOf(section);
    if (bySection !== null) return bySection;
  }
  for (const text of [own[0] ?? [], own[1] ?? [], own[2] ?? [], section]) {
    if (anyMatch(SELF_IDENTIFICATION, text)) return 'self_identification';
  }
  return null;
}

export function isSensitive(field: FormField): boolean {
  return sensitiveCategory(field) !== null;
}
