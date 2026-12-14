DROP TABLE IF EXISTS encounter_addenda, encounter_diagnoses, encounters, icd10_codes;
DROP FUNCTION IF EXISTS encounter_is_final(), diagnosis_is_open(), addendum_rules();
