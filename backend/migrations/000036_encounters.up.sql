-- Consultations (step 16a). A consultation is drafted while open; signing freezes it for good,
-- and later changes are addenda. Triggers enforce this even against a direct UPDATE.

-- Platform reference list, the same for every hospital: no tenant_id, read-only to the app.
CREATE TABLE icd10_codes (
    code   text PRIMARY KEY CHECK (code ~ '^[A-Z][0-9]{2}(\.[0-9A-Z]{1,4})?$'),
    title  text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    search text NOT NULL -- lower-case code and title
);
GRANT SELECT ON icd10_codes TO hms_app;

CREATE TABLE encounters (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    branch_id      uuid NOT NULL,
    patient_id     uuid NOT NULL,
    doctor_id      uuid NOT NULL,
    appointment_id uuid NOT NULL,
    status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'signed')),
    bp_systolic    smallint CHECK (bp_systolic BETWEEN 40 AND 300),
    bp_diastolic   smallint CHECK (bp_diastolic BETWEEN 20 AND 200),
    pulse          smallint CHECK (pulse BETWEEN 20 AND 250),
    temp_f10       smallint CHECK (temp_f10 BETWEEN 850 AND 1100), -- tenths of °F: 986 = 98.6
    spo2           smallint CHECK (spo2 BETWEEN 50 AND 100),
    weight_kg10    integer CHECK (weight_kg10 BETWEEN 5 AND 4000), -- tenths of kg
    complaint      text NOT NULL DEFAULT '' CHECK (char_length(complaint) <= 4000),
    history        text NOT NULL DEFAULT '' CHECK (char_length(history) <= 4000),
    exam           text NOT NULL DEFAULT '' CHECK (char_length(exam) <= 4000),
    plan           text NOT NULL DEFAULT '' CHECK (char_length(plan) <= 4000),
    rev            integer NOT NULL DEFAULT 1, -- draft saves, for "someone changed it meanwhile"
    signed_at      timestamptz,
    signed_by      uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, appointment_id),
    CHECK ((bp_systolic IS NULL) = (bp_diastolic IS NULL)),
    CHECK ((status = 'signed') = (signed_at IS NOT NULL AND signed_by IS NOT NULL)),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, appointment_id) REFERENCES appointments (tenant_id, id),
    FOREIGN KEY (tenant_id, signed_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX encounters_of_patient ON encounters (tenant_id, patient_id, created_at DESC);

CREATE TABLE encounter_diagnoses (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    encounter_id uuid NOT NULL,
    code         text NOT NULL REFERENCES icd10_codes(code),
    kind         text NOT NULL CHECK (kind IN ('provisional', 'final')),
    position     smallint NOT NULL CHECK (position BETWEEN 0 AND 19),
    PRIMARY KEY (tenant_id, encounter_id, code),
    FOREIGN KEY (tenant_id, encounter_id) REFERENCES encounters (tenant_id, id)
);

CREATE TABLE encounter_addenda (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    encounter_id uuid NOT NULL,
    version      integer NOT NULL CHECK (version >= 2), -- the signed record is version 1
    body         text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    by_user      uuid NOT NULL,
    client_key   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, encounter_id, version),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, encounter_id) REFERENCES encounters (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);

-- A signed consultation never changes, and is never deleted.
CREATE FUNCTION encounter_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'signed' THEN
        RAISE EXCEPTION 'a signed consultation cannot change' USING ERRCODE = 'P0001';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON encounters FOR EACH ROW EXECUTE FUNCTION encounter_is_final();

-- Diagnoses change only while their consultation is open.
CREATE FUNCTION diagnosis_is_open() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' AND EXISTS (SELECT 1 FROM encounters e WHERE e.tenant_id = OLD.tenant_id AND e.id = OLD.encounter_id AND e.status = 'signed')
       OR TG_OP <> 'DELETE' AND EXISTS (SELECT 1 FROM encounters e WHERE e.tenant_id = NEW.tenant_id AND e.id = NEW.encounter_id AND e.status = 'signed') THEN
        RAISE EXCEPTION 'a signed consultation cannot change' USING ERRCODE = 'P0001';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER open_only BEFORE INSERT OR UPDATE OR DELETE ON encounter_diagnoses FOR EACH ROW EXECUTE FUNCTION diagnosis_is_open();

-- Addenda: only on a signed consultation, and never changed.
CREATE FUNCTION addendum_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'addenda are insert-only' USING ERRCODE = 'P0001';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM encounters e WHERE e.tenant_id = NEW.tenant_id AND e.id = NEW.encounter_id AND e.status = 'signed') THEN
        RAISE EXCEPTION 'an addendum needs a signed consultation' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER rules BEFORE INSERT OR UPDATE OR DELETE ON encounter_addenda FOR EACH ROW EXECUTE FUNCTION addendum_rules();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['encounters', 'encounter_diagnoses', 'encounter_addenda'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;
GRANT SELECT, INSERT, UPDATE ON encounters TO hms_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON encounter_diagnoses TO hms_app;
GRANT SELECT, INSERT ON encounter_addenda TO hms_app;

-- A starting list of codes common in Indian OPDs (WHO ICD-10). HMS support can add more.
INSERT INTO icd10_codes (code, title, search)
SELECT code, title, lower(code || ' ' || title) FROM (VALUES
    ('A01.0', 'Typhoid fever'), ('A06.0', 'Acute amoebic dysentery'), ('A09', 'Infectious gastroenteritis and colitis, unspecified'),
    ('A15.0', 'Tuberculosis of lung'), ('A90', 'Dengue fever [classical dengue]'), ('A91', 'Dengue haemorrhagic fever'), ('A92.0', 'Chikungunya virus disease'),
    ('B01.9', 'Varicella without complication'), ('B05.9', 'Measles without complication'), ('B15.9', 'Hepatitis A without hepatic coma'),
    ('B16.9', 'Acute hepatitis B without delta-agent and without hepatic coma'), ('B20', 'HIV disease resulting in infectious and parasitic diseases'),
    ('B35.4', 'Tinea corporis'), ('B37.0', 'Candidal stomatitis'), ('B50.9', 'Plasmodium falciparum malaria, unspecified'), ('B54', 'Unspecified malaria'),
    ('B82.9', 'Intestinal parasitism, unspecified'), ('B86', 'Scabies'), ('B34.9', 'Viral infection, unspecified'),
    ('C50.9', 'Malignant neoplasm of breast, unspecified'), ('C34.9', 'Malignant neoplasm of bronchus or lung, unspecified'), ('C53.9', 'Malignant neoplasm of cervix uteri, unspecified'),
    ('D50.9', 'Iron deficiency anaemia, unspecified'), ('D64.9', 'Anaemia, unspecified'), ('D69.6', 'Thrombocytopenia, unspecified'),
    ('E03.9', 'Hypothyroidism, unspecified'), ('E05.9', 'Thyrotoxicosis, unspecified'), ('E10.9', 'Type 1 diabetes mellitus without complications'),
    ('E11.9', 'Type 2 diabetes mellitus without complications'), ('E11.6', 'Type 2 diabetes mellitus with other specified complications'),
    ('E11.4', 'Type 2 diabetes mellitus with neurological complications'), ('E11.2', 'Type 2 diabetes mellitus with renal complications'),
    ('E55.9', 'Vitamin D deficiency, unspecified'), ('E53.8', 'Deficiency of other specified B group vitamins'), ('E66.9', 'Obesity, unspecified'),
    ('E78.5', 'Hyperlipidaemia, unspecified'), ('E86', 'Volume depletion'), ('E87.1', 'Hypo-osmolality and hyponatraemia'), ('E87.6', 'Hypokalaemia'),
    ('F10.2', 'Mental and behavioural disorders due to use of alcohol, dependence syndrome'), ('F32.9', 'Depressive episode, unspecified'),
    ('F41.1', 'Generalized anxiety disorder'), ('F41.9', 'Anxiety disorder, unspecified'), ('F51.0', 'Nonorganic insomnia'), ('F20.9', 'Schizophrenia, unspecified'),
    ('G40.9', 'Epilepsy, unspecified'), ('G43.9', 'Migraine, unspecified'), ('G44.2', 'Tension-type headache'), ('G47.0', 'Disorders of initiating and maintaining sleep [insomnias]'),
    ('G51.0', 'Bell palsy'), ('G56.0', 'Carpal tunnel syndrome'), ('G62.9', 'Polyneuropathy, unspecified'),
    ('H10.9', 'Conjunctivitis, unspecified'), ('H25.9', 'Senile cataract, unspecified'), ('H40.9', 'Glaucoma, unspecified'), ('H52.1', 'Myopia'),
    ('H60.9', 'Otitis externa, unspecified'), ('H66.9', 'Otitis media, unspecified'), ('H61.2', 'Impacted cerumen'), ('H81.1', 'Benign paroxysmal vertigo'),
    ('I10', 'Essential (primary) hypertension'), ('I11.9', 'Hypertensive heart disease without (congestive) heart failure'),
    ('I20.9', 'Angina pectoris, unspecified'), ('I21.9', 'Acute myocardial infarction, unspecified'), ('I25.1', 'Atherosclerotic heart disease'),
    ('I48', 'Atrial fibrillation and flutter'), ('I50.9', 'Heart failure, unspecified'), ('I63.9', 'Cerebral infarction, unspecified'),
    ('I64', 'Stroke, not specified as haemorrhage or infarction'), ('I83.9', 'Varicose veins of lower extremities without ulcer or inflammation'),
    ('I84.9', 'Unspecified haemorrhoids without complication'), ('I95.9', 'Hypotension, unspecified'),
    ('J00', 'Acute nasopharyngitis [common cold]'), ('J01.9', 'Acute sinusitis, unspecified'), ('J02.9', 'Acute pharyngitis, unspecified'),
    ('J03.9', 'Acute tonsillitis, unspecified'), ('J06.9', 'Acute upper respiratory infection, unspecified'), ('J11.1', 'Influenza with other respiratory manifestations, virus not identified'),
    ('J18.9', 'Pneumonia, unspecified'), ('J20.9', 'Acute bronchitis, unspecified'), ('J30.4', 'Allergic rhinitis, unspecified'),
    ('J32.9', 'Chronic sinusitis, unspecified'), ('J44.9', 'Chronic obstructive pulmonary disease, unspecified'), ('J45.9', 'Asthma, unspecified'),
    ('K02.9', 'Dental caries, unspecified'), ('K21.9', 'Gastro-oesophageal reflux disease without oesophagitis'), ('K25.9', 'Gastric ulcer, unspecified'),
    ('K29.7', 'Gastritis, unspecified'), ('K30', 'Dyspepsia'), ('K35.8', 'Acute appendicitis, other and unspecified'), ('K40.9', 'Unilateral or unspecified inguinal hernia, without obstruction or gangrene'),
    ('K52.9', 'Noninfective gastroenteritis and colitis, unspecified'), ('K58.9', 'Irritable bowel syndrome without diarrhoea'), ('K59.0', 'Constipation'),
    ('K60.2', 'Anal fissure, unspecified'), ('K70.3', 'Alcoholic cirrhosis of liver'), ('K76.0', 'Fatty (change of) liver, not elsewhere classified'),
    ('K80.2', 'Calculus of gallbladder without cholecystitis'), ('K85.9', 'Acute pancreatitis, unspecified'),
    ('L01.0', 'Impetigo'), ('L02.9', 'Cutaneous abscess, furuncle and carbuncle, unspecified'), ('L03.9', 'Cellulitis, unspecified'),
    ('L20.9', 'Atopic dermatitis, unspecified'), ('L23.9', 'Allergic contact dermatitis, unspecified cause'), ('L30.9', 'Dermatitis, unspecified'),
    ('L40.0', 'Psoriasis vulgaris'), ('L50.9', 'Urticaria, unspecified'), ('L70.0', 'Acne vulgaris'),
    ('M10.9', 'Gout, unspecified'), ('M17.9', 'Gonarthrosis, unspecified'), ('M19.9', 'Arthrosis, unspecified'), ('M06.9', 'Rheumatoid arthritis, unspecified'),
    ('M25.5', 'Pain in joint'), ('M47.8', 'Other spondylosis'), ('M54.2', 'Cervicalgia'), ('M54.4', 'Lumbago with sciatica'), ('M54.5', 'Low back pain'),
    ('M62.6', 'Muscle strain'), ('M75.0', 'Adhesive capsulitis of shoulder'), ('M79.1', 'Myalgia'), ('M81.9', 'Osteoporosis, unspecified'),
    ('N18.9', 'Chronic kidney disease, unspecified'), ('N20.0', 'Calculus of kidney'), ('N23', 'Unspecified renal colic'), ('N39.0', 'Urinary tract infection, site not specified'),
    ('N40', 'Hyperplasia of prostate'), ('N76.0', 'Acute vaginitis'), ('N92.0', 'Excessive and frequent menstruation with regular cycle'),
    ('N94.6', 'Dysmenorrhoea, unspecified'), ('N97.9', 'Female infertility, unspecified'), ('E28.2', 'Polycystic ovarian syndrome'),
    ('O21.0', 'Mild hyperemesis gravidarum'), ('O24.4', 'Diabetes mellitus arising in pregnancy'), ('O13', 'Gestational [pregnancy-induced] hypertension without significant proteinuria'),
    ('O80', 'Single spontaneous delivery'), ('Z34.9', 'Supervision of normal pregnancy, unspecified'),
    ('P59.9', 'Neonatal jaundice, unspecified'), ('R05', 'Cough'), ('R06.0', 'Dyspnoea'), ('R07.4', 'Chest pain, unspecified'),
    ('R10.4', 'Other and unspecified abdominal pain'), ('R11', 'Nausea and vomiting'), ('R19.7', 'Diarrhoea, unspecified'), ('R42', 'Dizziness and giddiness'),
    ('R50.9', 'Fever, unspecified'), ('R51', 'Headache'), ('R53', 'Malaise and fatigue'), ('R55', 'Syncope and collapse'), ('R56.0', 'Febrile convulsions'),
    ('R63.4', 'Abnormal weight loss'), ('R73.0', 'Abnormal glucose tolerance test'),
    ('S06.0', 'Concussion'), ('S52.5', 'Fracture of lower end of radius'), ('S61.9', 'Open wound of wrist and hand part, part unspecified'),
    ('S82.6', 'Fracture of lateral malleolus'), ('S93.4', 'Sprain and strain of ankle'), ('T14.0', 'Superficial injury of unspecified body region'),
    ('T63.0', 'Toxic effect: snake venom'), ('T78.4', 'Allergy, unspecified'), ('W54', 'Bitten or struck by dog'),
    ('Z00.0', 'General medical examination'), ('Z00.1', 'Routine child health examination'), ('Z09.9', 'Follow-up examination after unspecified treatment for other conditions'),
    ('Z23', 'Need for immunization against single bacterial diseases'), ('Z30.0', 'General counselling and advice on contraception'),
    ('Z71.9', 'Counselling, unspecified'), ('Z76.0', 'Issue of repeat prescription'),
    ('U07.1', 'COVID-19, virus identified')
) AS seed(code, title);
