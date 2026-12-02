import { Group, NumberInput, Select } from '@mantine/core';
import { useMemo, useState } from 'react';
import { useFormatters } from '@/shared/i18n/format';
import { currencyCodes, fromMinor, minorDigits, separators, toMinor, type Money } from './money';

export interface MoneyInputProps {
  value: Money | null;
  /** null when the amount is cleared. */
  onChange: (value: Money | null) => void;
  amountLabel: string;
  currencyLabel: string;
  description?: string;
  error?: string | null;
  /** The currency offered while there is no value. */
  defaultCurrency?: string;
}

/**
 * The one money input of the app: the amount in major units, written in the interface language's
 * number format, and the currency; it hands out integer minor units (`Money`).
 */
export function MoneyInput({
  value,
  onChange,
  amountLabel,
  currencyLabel,
  description,
  error,
  defaultCurrency = 'EUR',
}: MoneyInputProps) {
  const { locale } = useFormatters();
  // The currency chosen while there is no amount yet.
  const [pending, setPending] = useState(defaultCurrency);
  const currency = value?.currency ?? pending;
  const digits = minorDigits(currency);
  const { group, decimal } = useMemo(() => separators(locale), [locale]);
  const currencies = useMemo(() => currencyCodes(), []);

  return (
    <Group align="flex-start" gap="xs" wrap="nowrap">
      <Select
        label={currencyLabel}
        data={currencies}
        value={currency}
        searchable
        allowDeselect={false}
        w={110}
        onChange={(next) => {
          if (!next) return;
          setPending(next);
          if (value)
            onChange({ currency: next, amount_minor: toMinor(fromMinor(value.amount_minor, value.currency), next) });
        }}
        comboboxProps={{ withinPortal: true }}
      />
      <NumberInput
        style={{ flex: 1 }}
        label={amountLabel}
        description={description}
        error={error}
        value={value ? fromMinor(value.amount_minor, value.currency) : ''}
        onChange={(next) => {
          if (next === '' || typeof next !== 'number' || Number.isNaN(next)) {
            onChange(null);
            return;
          }
          onChange({ currency, amount_minor: toMinor(next, currency) });
        }}
        min={0}
        max={Math.floor(Number.MAX_SAFE_INTEGER / 10 ** digits)}
        allowNegative={false}
        decimalScale={digits}
        thousandSeparator={group}
        decimalSeparator={decimal}
        inputMode="decimal"
      />
    </Group>
  );
}
