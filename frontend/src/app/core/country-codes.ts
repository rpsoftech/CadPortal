/** Country codes for phone numbers, India first: the code is stored as digits, without the +. */
export const COUNTRY_CODES: readonly { code: string; name: string }[] = [
  { code: '91', name: 'India' },
  { code: '971', name: 'United Arab Emirates' },
  { code: '1', name: 'USA / Canada' },
  { code: '44', name: 'United Kingdom' },
  { code: '977', name: 'Nepal' },
  { code: '880', name: 'Bangladesh' },
  { code: '94', name: 'Sri Lanka' },
  { code: '65', name: 'Singapore' },
  { code: '60', name: 'Malaysia' },
  { code: '66', name: 'Thailand' },
  { code: '852', name: 'Hong Kong' },
  { code: '61', name: 'Australia' },
  { code: '966', name: 'Saudi Arabia' },
  { code: '974', name: 'Qatar' },
  { code: '968', name: 'Oman' },
  { code: '965', name: 'Kuwait' },
  { code: '973', name: 'Bahrain' },
  { code: '254', name: 'Kenya' },
  { code: '27', name: 'South Africa' },
];

export const DEFAULT_COUNTRY_CODE = '91';
