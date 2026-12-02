import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { theme } from '@/theme';
import { formatMoney, fromMinor, isCurrencyCode, minorDigits, separators, toMinor, type Money } from './money';
import { MoneyInput } from './MoneyInput';

describe('money', () => {
  it('knows the minor digits of a currency', () => {
    expect(minorDigits('EUR')).toBe(2);
    expect(minorDigits('HUF')).toBe(2);
    expect(minorDigits('JPY')).toBe(0);
    expect(minorDigits('KWD')).toBe(3);
  });

  it('converts major units to integer minor units without float errors', () => {
    expect(toMinor(1999.99, 'EUR')).toBe(199999);
    expect(toMinor(1.005, 'EUR')).toBe(101);
    expect(toMinor(0.1 + 0.2, 'EUR')).toBe(30);
    expect(toMinor(24_000_000, 'HUF')).toBe(2_400_000_000);
    expect(toMinor(1500, 'JPY')).toBe(1500);
    expect(toMinor(1.2345, 'KWD')).toBe(1235);
    expect(Number.isInteger(toMinor(12.3456, 'EUR'))).toBe(true);
    expect(fromMinor(199999, 'EUR')).toBe(1999.99);
    expect(fromMinor(1500, 'JPY')).toBe(1500);
  });

  it('formats money in the interface language', () => {
    expect(formatMoney({ amount_minor: 199999, currency: 'EUR' }, 'en')).toBe('€1,999.99');
    // 2 400 000 000 fillér are 24 million forints, however many digits the browser shows.
    const huf = new Intl.NumberFormat('hu', { style: 'currency', currency: 'HUF' }).format(24_000_000);
    expect(formatMoney({ amount_minor: 2_400_000_000, currency: 'HUF' }, 'hu')).toBe(huf);
  });

  it('checks codes and separators', () => {
    expect(isCurrencyCode('HUF')).toBe(true);
    expect(isCurrencyCode('huf')).toBe(false);
    expect(separators('en')).toEqual({ group: ',', decimal: '.' });
    expect(separators('hu').decimal).toBe(',');
  });
});

function Harness({ initial }: { initial: Money | null }) {
  const [value, setValue] = useState<Money | null>(initial);
  return (
    <MantineProvider theme={theme} env="test">
      <MoneyInput value={value} onChange={setValue} amountLabel="Amount" currencyLabel="Currency" />
      <output data-testid="value">{JSON.stringify(value)}</output>
    </MantineProvider>
  );
}

describe('MoneyInput', () => {
  it('shows minor units as major units and hands out integers', async () => {
    await i18next.changeLanguage('en');
    render(<Harness initial={{ amount_minor: 199999, currency: 'EUR' }} />);
    const amount = screen.getByLabelText('Amount');
    expect(amount).toHaveValue('1,999.99');
    fireEvent.change(amount, { target: { value: '2,500.5' } });
    expect(JSON.parse(screen.getByTestId('value').textContent)).toEqual({ amount_minor: 250050, currency: 'EUR' });
    fireEvent.change(amount, { target: { value: '' } });
    expect(screen.getByTestId('value').textContent).toBe('null');
  });

  it('uses the Hungarian number format in Hungarian', async () => {
    await i18next.changeLanguage('hu');
    render(<Harness initial={{ amount_minor: 2_400_000_000, currency: 'HUF' }} />);
    expect(screen.getByLabelText<HTMLInputElement>('Amount').value.replace(/\s/g, ' ')).toBe('24 000 000');
  });
});
