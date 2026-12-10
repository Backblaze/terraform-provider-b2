######################################################################
#
# File: python-bindings/tests/test_restricted_key_bucket_read.py
#
# Copyright 2026 Backblaze Inc. All Rights Reserved.
#
# License https://www.backblaze.com/using_b2_code.html
#
######################################################################

# A key restricted to one bucket makes b2sdk cache that bucket as id and name
# only (authorize_account -> _populate_bucket_cache_from_key). get_bucket_by_id
# returns the cache entry and never calls b2_list_buckets, so refresh reports
# file lock, encryption, lifecycle rules and revision as defaults.

from b2sdk.v3 import B2Api, InMemoryAccountInfo

from b2_terraform import provider_tool
from b2_terraform.provider_tool import Bucket

BUCKET_ID = '4a48fe8875c6214145260818'
BUCKET_NAME = 'locked-bucket'
ACCOUNT_ID = 'account-id'


def service_bucket():
    """b2_list_buckets payload for a locked private bucket. The name cache has none of this."""
    return {
        'buckets': [
            {
                'accountId': ACCOUNT_ID,
                'bucketId': BUCKET_ID,
                'bucketName': BUCKET_NAME,
                'bucketType': 'allPrivate',
                'bucketInfo': {'color': 'blue'},
                'corsRules': [],
                'lifecycleRules': [
                    {
                        'daysFromHidingToDeleting': 1,
                        'daysFromUploadingToHiding': 35,
                        'fileNamePrefix': '',
                    }
                ],
                'revision': 6,
                'options': ['s3'],
                'defaultServerSideEncryption': {
                    'isClientAuthorizedToRead': True,
                    'value': {'algorithm': 'AES256', 'mode': 'SSE-B2'},
                },
                'fileLockConfiguration': {
                    'isClientAuthorizedToRead': True,
                    'value': {
                        'isFileLockEnabled': True,
                        'defaultRetention': {
                            'mode': 'compliance',
                            'period': {'duration': 30, 'unit': 'days'},
                        },
                    },
                },
            }
        ]
    }


def restricted_provider(monkeypatch, *, buckets_response, allowed_buckets):
    """Provider API whose account is already authorized, with no network."""
    account_info = InMemoryAccountInfo()
    api = B2Api(account_info=account_info)
    allowed = {
        'capabilities': [
            'listBuckets',
            'readBuckets',
            'readBucketEncryption',
            'readBucketRetentions',
        ],
        'buckets': allowed_buckets,
        'namePrefix': None,
    }
    monkeypatch.setattr(account_info, 'get_allowed', lambda: allowed)
    monkeypatch.setattr(account_info, 'get_account_id', lambda: ACCOUNT_ID)
    api._populate_bucket_cache_from_key()
    listed = []

    def list_buckets(account_id, bucket_id=None, bucket_name=None):
        listed.append(
            {'account_id': account_id, 'bucket_id': bucket_id, 'bucket_name': bucket_name}
        )
        return buckets_response

    monkeypatch.setattr(api.session, 'list_buckets', list_buckets)
    monkeypatch.setattr(api.session, 'update_bucket', lambda *args, **kwargs: {})
    provider = provider_tool.ProviderTool()
    provider.__dict__['api'] = api
    return provider, api, listed


def assert_service_bucket(result):
    lock = result['fileLockConfiguration']
    assert lock.get('isFileLockEnabled') is True
    assert lock['defaultRetention'] == {
        'mode': 'compliance',
        'period': {'duration': 30, 'unit': 'days'},
    }
    assert result.get('bucketType') == 'allPrivate'
    assert result['bucketInfo'] == {'color': 'blue'}
    assert result['revision'] == 6
    assert result['defaultServerSideEncryption'] == {'mode': 'SSE-B2', 'algorithm': 'AES256'}
    assert result['lifecycleRules'][0]['daysFromHidingToDeleting'] == 1
    assert 's3' in result['options']


def test_restricted_key_read_returns_service_bucket(monkeypatch):
    provider, api, listed = restricted_provider(
        monkeypatch,
        buckets_response=service_bucket(),
        allowed_buckets=[{'id': BUCKET_ID, 'name': BUCKET_NAME}],
    )
    assert api.cache.get_bucket_name_or_none_from_bucket_id(BUCKET_ID) == BUCKET_NAME

    result = Bucket(provider).resource_read(bucket_id=BUCKET_ID)

    assert listed == [{'account_id': ACCOUNT_ID, 'bucket_id': BUCKET_ID, 'bucket_name': None}]
    assert_service_bucket(result)


def test_restricted_key_update_reread_returns_service_bucket(monkeypatch):
    provider, api, listed = restricted_provider(
        monkeypatch,
        buckets_response=service_bucket(),
        allowed_buckets=[{'id': BUCKET_ID, 'name': BUCKET_NAME}],
    )
    assert api.cache.get_bucket_name_or_none_from_bucket_id(BUCKET_ID) == BUCKET_NAME

    result = Bucket(provider).resource_update(
        bucket_id=BUCKET_ID,
        account_id=ACCOUNT_ID,
        bucket_type='allPrivate',
        bucket_info={'color': 'blue'},
        cors_rules=[],
        file_lock_configuration=[],
        default_server_side_encryption=[],
        lifecycle_rules=[],
    )

    assert listed == [{'account_id': ACCOUNT_ID, 'bucket_id': BUCKET_ID, 'bucket_name': None}]
    assert_service_bucket(result)


def test_restricted_key_read_of_missing_bucket_is_empty(monkeypatch):
    provider, _api, listed = restricted_provider(
        monkeypatch,
        buckets_response={'buckets': []},
        allowed_buckets=[{'id': BUCKET_ID, 'name': BUCKET_NAME}],
    )

    result = Bucket(provider).resource_read(bucket_id=BUCKET_ID)

    assert listed == [{'account_id': ACCOUNT_ID, 'bucket_id': BUCKET_ID, 'bucket_name': None}]
    assert result is None


def test_unrestricted_key_read_returns_service_bucket(monkeypatch):
    provider, api, listed = restricted_provider(
        monkeypatch,
        buckets_response=service_bucket(),
        allowed_buckets=[],
    )
    assert api.cache.get_bucket_name_or_none_from_bucket_id(BUCKET_ID) is None

    result = Bucket(provider).resource_read(bucket_id=BUCKET_ID)

    assert listed == [{'account_id': ACCOUNT_ID, 'bucket_id': BUCKET_ID, 'bucket_name': None}]
    assert_service_bucket(result)
