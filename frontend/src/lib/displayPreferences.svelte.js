/** @type {{
 * dateTimeStyle: 'system_short' | 'iso' | 'commander',
 * dateTimePrecision: 'minutes' | 'seconds',
 * fileSizeStyle: 'raw_bytes' | 'decimal' | 'iec' | 'commander_kib',
 * tooltipDisclosure: 'option' | 'always',
 * iconSet: 'rizek' | 'system'
 * }} */
export const panelsDisplayPreferences = $state({
  dateTimeStyle: 'commander',
  dateTimePrecision: 'minutes',
  fileSizeStyle: 'raw_bytes',
  tooltipDisclosure: 'option',
  iconSet: 'rizek',
})

/** @param {{
 * dateTimeStyle: 'system_short' | 'iso' | 'commander',
 * dateTimePrecision: 'minutes' | 'seconds',
 * fileSizeStyle: 'raw_bytes' | 'decimal' | 'iec' | 'commander_kib',
 * tooltipDisclosure: 'option' | 'always',
 * iconSet: 'rizek' | 'system'
 * }} preferences */
export function applyPanelsDisplayPreferences(preferences) {
  panelsDisplayPreferences.dateTimeStyle = preferences.dateTimeStyle
  panelsDisplayPreferences.dateTimePrecision = preferences.dateTimePrecision
  panelsDisplayPreferences.fileSizeStyle = preferences.fileSizeStyle
  panelsDisplayPreferences.tooltipDisclosure = preferences.tooltipDisclosure
  panelsDisplayPreferences.iconSet = preferences.iconSet
}
