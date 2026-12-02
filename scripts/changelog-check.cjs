// Pull-request changelog check, run by actions/github-script in .github/workflows/ci.yml and tested by
// b2/changelog_check_test.go.
// Port of zattoo/changelog 2.0.0 (0525217, src/index.js and src/validate.js) with the inputs ci.yml used: no
// `sources` or `exclude`, skip label `-changelog`. Changes from upstream: the modified-file list is paginated,
// and the release-branch rules are dropped (they need a package.json, which this repository does not have).
//
// MIT License
//
// Copyright (c) 2020 Zattoo
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.
'use strict';

const fs = require('node:fs');

const SKIP_LABEL = '-changelog';
const CHANGE_TYPES = ['Added', 'Changed', 'Deprecated', 'Removed', 'Fixed', 'Security', 'Infrastructure', 'Updated'];

const reH2 = /^##\s\[?(Unreleased)\]?|^##\s\[((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?:-(?:(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+(?:[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?)\]\s*\W\s*(Unreleased|(?:\d\d?\d?\d?[-/.]\d\d?[-/.]\d\d?\d?\d))( \[YANKED\])?$/;

const checkHeadingSpaces = (text, level) => new RegExp(`^${'#'.repeat(level)}\\s([^\\s].*)$`).test(text);

const isPrerelease = (version) => ['alpha', 'rc', 'beta', 'dev'].some((name) => version.toLowerCase().includes(name));

// eslint-disable-next-line consistent-return
const compareSemVer = (a, b) => {
  if (a.split('-')[0] === b.split('-')[0]) {
    return 0;
  }
  const pa = a.split('.');
  const pb = b.split('.');
  for (let i = 0; i < 3; i += 1) {
    const na = Number(pa[i]);
    const nb = Number(pb[i]);
    if (na > nb) return 1;
    if (nb > na) return -1;
    if (!isNaN(na) && isNaN(nb)) return 1;
    if (isNaN(na) && !isNaN(nb)) return -1;
  }
};

const validateDate = (date) => {
  const [year, month, day] = date.replace(/\./g, '-').split('-');
  const parsed = Number(year) < 1000 ? Date.parse(`${day}-${month}-${year}`) : Date.parse(`${year}-${month}-${day}`);
  return parsed || false;
};

const isUnreleased = (unreleased, date) => Boolean(unreleased) || date === 'Unreleased';

const validateChangelog = (text, core) => {
  const errors = [];
  const skeleton = { titles: [], versions: [], versionsContent: {}, versionText: {} };
  let lastVersion = null;
  const lines = text.split('\n');

  lines.forEach((line, i) => {
    const lineNumber = i + 1;
    const [, title] = line.match(/^#[ ]{1,}(.+)$/) || [];
    const version = line.match(/^##[ ]{1,}.+/);
    const type = line.match(/^###[ ]{1,}.+/);

    if (title) {
      skeleton.titles.push({ value: title, lineNumber });
      if (!checkHeadingSpaces(line, 1)) errors.push({ message: 'Title has incorrect spaces', lines: [lineNumber] });
      if (lines[i - 1] !== undefined) errors.push({ message: 'Title should be the fist line of the document', lines: [lineNumber] });
    } else if (version) {
      const [, unreleased, versionValue, date] = line.match(reH2) || [];
      if (!isUnreleased(unreleased, date)) {
        if (!line.includes(' - ')) errors.push({ message: 'Use a valid dash separation " - " between the version and date', lines: [lineNumber] });
        if (!date) errors.push({ message: 'A valid date is required for a version', lines: [lineNumber] });
        if (date && !validateDate(date)) errors.push({ message: `Date "${date}" is not valid`, lines: [lineNumber] });
      }
      if (!checkHeadingSpaces(line, 2)) errors.push({ message: 'Has incorrect spaces', lines: [lineNumber] });
      if (lines[i - 1] !== '') errors.push({ message: 'A version heading needs an empty line before', lines: [lineNumber] });
      if (lines[i + 1] !== '') errors.push({ message: 'A version heading needs an empty line after', lines: [lineNumber] });
      if (unreleased || versionValue) {
        skeleton.versions.push({ value: unreleased || versionValue, lineNumber, date: unreleased || date });
      } else {
        errors.push({ message: 'Is not a valid version', lines: [lineNumber] });
      }
      lastVersion = unreleased || versionValue;
    } else if (type) {
      const [, typeValue] = line.match(new RegExp(`^###\\s+(${CHANGE_TYPES.join('|')})$`)) || [];
      if (!typeValue) {
        errors.push({ message: `Is not a valid type of (${CHANGE_TYPES.join('|')})`, lines: [lineNumber] });
      } else {
        (skeleton.versionsContent[lastVersion] ||= []).push({ value: typeValue, lineNumber });
      }
      if (!checkHeadingSpaces(line, 3)) errors.push({ message: 'Type has incorrect spaces', lines: [lineNumber] });
      if (lines[i - 1] !== '') errors.push({ message: 'A type heading needs an empty line before', lines: [lineNumber] });
      if (lines[i + 1] === '') errors.push({ message: "A type heading can't have an empty line after", lines: [lineNumber] });
    } else if (line !== '' && lastVersion) {
      (skeleton.versionText[lastVersion] ||= []).push({ lineNumber, value: line });
    }
  });

  if (skeleton.titles.length === 0) {
    errors.push({ message: 'No title is present' });
  } else if (skeleton.titles.length > 1) {
    errors.push({ message: 'Only one title is allowed', lines: skeleton.titles.map((t) => t.lineNumber) });
  }

  const unreleasedVersions = skeleton.versions.filter((v) => v.date === 'Unreleased');
  if (unreleasedVersions.length > 1) {
    errors.push({ message: 'Only one unreleased version is permitted', lines: unreleasedVersions.map((v) => v.lineNumber) });
  }

  const unreleasedIndex = skeleton.versions.findIndex((v) => v.value.toLowerCase().includes('unreleased'));
  if (unreleasedIndex > 0) {
    errors.push({ message: 'Unreleased version must be the fist version heading', lines: [skeleton.versions[unreleasedIndex].lineNumber] });
  }

  const repeatedCounts = skeleton.versions.reduce((acc, v) => {
    acc[v.value] = ++acc[v.value] || 0;
    return acc;
  }, {});
  const repeatedVersions = skeleton.versions.filter((v) => repeatedCounts[v.value]);
  if (repeatedVersions.length) {
    errors.push({ message: 'Version repeated on lines', lines: repeatedVersions.map((v) => v.lineNumber) });
  }

  skeleton.versions.forEach((version, i) => {
    const prev = skeleton.versions[i - 1];
    if (prev && prev.value !== 'Unreleased' && prev.value !== undefined
        && compareSemVer(prev.value, version.value) === -1 && !isPrerelease(version.value)) {
      errors.push({ message: "Previous version can't be smaller than the next one", lines: [prev.lineNumber, version.lineNumber] });
    }
  });

  Object.entries(skeleton.versionsContent).forEach(([version, headings]) => {
    if (new Set(headings.map((h) => h.value)).size !== headings.length) {
      errors.push({ message: `Version "${version}" can't have repeated headings`, lines: [skeleton.versions.find((v) => v.value === version).lineNumber] });
    }
  });

  if (errors.length) {
    const log = [];
    errors.forEach((error) => {
      log.push(`\n${error.message}`);
      (error.lines || []).forEach((line, i) => {
        log.push(`${i === error.lines.length - 1 ? ' └─ ' : ' ├─ '}Line: ${line}, ${lines[line - 1]}`);
      });
    });
    throw new Error(log.join('\n'));
  }

  const latest = skeleton.versions[0];
  if (core) core.debug(JSON.stringify(skeleton));
  return { isUnreleased: isUnreleased(latest.unreleased, latest.date), version: latest.value, date: latest.date, skeleton };
};

module.exports = async ({ github, context, core }) => {
  const pr = context.payload.pull_request;
  const { owner, repo } = context.repo;

  try {
    if (pr.labels.some((label) => label.name === SKIP_LABEL)) {
      core.info(`Ignore the action due to label ${SKIP_LABEL}`);
      return;
    }

    const modifiedFiles = (await github.paginate(github.rest.pulls.listFiles, {
      owner, repo, pull_number: pr.number, per_page: 100,
    })).map((file) => file.filename);

    if (!modifiedFiles.includes('CHANGELOG.md')) {
      throw new Error('Files in "root" have been modified but "CHANGELOG.md" was not modified');
    }

    validateChangelog(fs.readFileSync('CHANGELOG.md', 'utf-8'), core);
  } catch (error) {
    core.debug(error.stack);
    core.setFailed(error.message);
  }
};

module.exports.validateChangelog = validateChangelog;
